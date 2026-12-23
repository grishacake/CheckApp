package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"app-grabber-backend/internal/app"
	"app-grabber-backend/internal/metadata"
	"app-grabber-backend/internal/model"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/tidwall/gjson"
)

type AppRepository struct {
	pool *pgxpool.Pool
}

var _ app.CardRepository = (*AppRepository)(nil)

func NewAppRepository(pool *pgxpool.Pool) *AppRepository {
	return &AppRepository{pool: pool}
}

// GetFresh checks freshness against the database clock, not the server timezone.
func (r *AppRepository) GetFresh(ctx context.Context, storeCode, packageName string, ttl time.Duration) (model.App, error) {
	if err := ctx.Err(); err != nil {
		return model.App{}, err
	}
	if ttl <= 0 {
		return model.App{}, app.ErrNotFound
	}
	var metadata []byte
	err := r.pool.QueryRow(ctx, `
		SELECT sa.metadata
		FROM public.store_apps sa
		JOIN public.stores s ON s.id = sa.store_id
		WHERE s.code = $1 AND s.is_active = TRUE AND sa.store_app_id = $2
		  AND sa.scraped_at > NOW() - make_interval(secs => $3::double precision)
		  AND sa.scraped_at <= NOW()`, storeCode, packageName, ttl.Seconds()).Scan(&metadata)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.App{}, app.ErrNotFound
	}
	if err != nil {
		return model.App{}, fmt.Errorf("read cached app: %w", err)
	}
	card, err := decodeStoredApp(metadata, packageName)
	if card.Legacy {
		return model.App{}, app.ErrNotFound
	}
	return card, err
}

// Only records scraped within the maxAge interval are considered.
func (r *AppRepository) SearchByText(ctx context.Context, storeCode, query string, limit int, maxAge time.Duration) ([]model.App, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if maxAge <= 0 || limit <= 0 || strings.TrimSpace(query) == "" {
		return nil, nil
	}

	rows, err := r.pool.Query(ctx, `
		SELECT sa.store_app_id, sa.metadata
		FROM public.store_apps sa
		JOIN public.stores s ON s.id = sa.store_id
		WHERE s.code = $1 AND s.is_active = TRUE
		  AND sa.metadata ? 'screenshots'
		  AND (sa.search_vector @@ plainto_tsquery('russian', $2) OR sa.search_vector @@ plainto_tsquery('simple', $2)
		       OR strpos(lower(sa.store_app_id), lower($2)) > 0)
		  AND sa.scraped_at > NOW() - make_interval(secs => $3::double precision)
		  AND sa.scraped_at <= NOW()
		ORDER BY (lower(sa.store_app_id) = lower($2)) DESC,
		         (strpos(lower(sa.store_app_id), lower($2)) > 0) DESC,
		         (ts_rank(sa.search_vector, plainto_tsquery('russian', $2)) + ts_rank(sa.search_vector, plainto_tsquery('simple', $2))) DESC, sa.store_app_id
		LIMIT $4`, storeCode, strings.TrimSpace(query), maxAge.Seconds(), limit)
	if err != nil {
		return nil, fmt.Errorf("search local apps: %w", err)
	}
	defer rows.Close()

	var results []model.App
	for rows.Next() {
		var storeAppID string
		var metadata []byte
		if err := rows.Scan(&storeAppID, &metadata); err != nil {
			return nil, fmt.Errorf("scan local app: %w", err)
		}
		card, err := decodeStoredApp(metadata, storeAppID)
		if err != nil {
			continue
		}
		results = append(results, card)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate local apps: %w", err)
	}
	return results, nil
}

func decodeStoredApp(data []byte, packageName string) (model.App, error) {
	var card model.App
	if err := json.Unmarshal(data, &card); err != nil {
		return model.App{}, fmt.Errorf("decode cached app: %w", err)
	}
	if card.PackageName != packageName || strings.TrimSpace(card.Name) == "" {
		return model.App{}, errors.New("cached app metadata is incomplete or has a different package name")
	}
	// New cards always include this key, even if the store returned no images.
	if !gjson.GetBytes(data, "screenshots").Exists() {
		card.Legacy = true
		metadata.NormalizeLabels(&card)
	}
	return card, nil
}

// Save writes the whole result in one transaction, keeping existing card IDs.
func (r *AppRepository) Save(ctx context.Context, storeCode string, cards []model.App) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(cards) == 0 {
		return nil
	}
	type preparedCard struct {
		card     model.App
		metadata []byte
	}
	prepared := make([]preparedCard, 0, len(cards))
	for _, card := range cards {
		if strings.TrimSpace(card.PackageName) == "" || strings.TrimSpace(card.Name) == "" {
			return errors.New("save app: package name and name are required")
		}
		metadata, err := json.Marshal(card)
		if err != nil {
			return fmt.Errorf("encode app metadata: %w", err)
		}
		prepared = append(prepared, preparedCard{card: card, metadata: metadata})
	}
	// A consistent lock order prevents deadlocks between overlapping searches.
	// Sort our copy, preserving the response order returned by Google Play.
	sort.SliceStable(prepared, func(i, j int) bool {
		return prepared[i].card.PackageName < prepared[j].card.PackageName
	})

	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return fmt.Errorf("begin app save: %w", err)
	}
	defer func() {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(rollbackCtx)
	}()

	var storeID int32
	if err := tx.QueryRow(ctx, `
		SELECT id FROM public.stores
		WHERE code = $1 AND is_active = TRUE FOR SHARE`, storeCode).Scan(&storeID); err != nil {
		return fmt.Errorf("find active store: %w", err)
	}
	for _, item := range prepared {
		// Serialize concurrent creation of the same package before creating its
		// parent, so no unused apps rows are left by competing requests.
		lockKey := fmt.Sprintf("checkapp:store-app:%d:%s", storeID, item.card.PackageName)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey); err != nil {
			return fmt.Errorf("lock app for save: %w", err)
		}
		var appID string
		err := tx.QueryRow(ctx, `
			SELECT app_id::text FROM public.store_apps
			WHERE store_id = $1 AND store_app_id = $2 FOR UPDATE`, storeID, item.card.PackageName).Scan(&appID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if err := tx.QueryRow(ctx, `
				INSERT INTO public.apps (name) VALUES ($1) RETURNING id::text`, item.card.Name).Scan(&appID); err != nil {
				return fmt.Errorf("insert app: %w", err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO public.store_apps (app_id, store_id, store_app_id, metadata, scraped_at, search_vector)
				VALUES ($1, $2, $3, $4, clock_timestamp(), to_tsvector('russian', $5) || to_tsvector('simple', $5))`,
				appID, storeID, item.card.PackageName, item.metadata, item.card.Name); err != nil {
				return fmt.Errorf("insert store app: %w", err)
			}
		case err != nil:
			return fmt.Errorf("find store app: %w", err)
		default:
			if _, err := tx.Exec(ctx, `
				UPDATE public.apps SET name = $2, updated_at = clock_timestamp()
				WHERE id = $1`, appID, item.card.Name); err != nil {
				return fmt.Errorf("update app: %w", err)
			}
			if _, err := tx.Exec(ctx, `
				UPDATE public.store_apps
				SET metadata = $3, scraped_at = clock_timestamp(),
				    search_vector = to_tsvector('russian', $4) || to_tsvector('simple', $4)
				WHERE store_id = $1 AND store_app_id = $2`,
				storeID, item.card.PackageName, item.metadata, item.card.Name); err != nil {
				return fmt.Errorf("update store app: %w", err)
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit app save: %w", err)
	}
	return nil
}

// Lookup also returns expired cards so comparisons can survive a store outage.
func (r *AppRepository) Lookup(ctx context.Context, store, id string) (model.App, time.Time, error) {
	var data []byte
	var at time.Time
	err := r.pool.QueryRow(ctx, `SELECT sa.metadata,sa.scraped_at FROM public.store_apps sa
 JOIN public.stores s ON sa.store_id=s.id WHERE s.code=$1 AND s.is_active AND sa.store_app_id=$2`, store, id).Scan(&data, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.App{}, at, app.ErrNotFound
	}
	if err != nil {
		return model.App{}, at, err
	}
	card, err := decodeStoredApp(data, id)
	return card, at.UTC(), err
}
