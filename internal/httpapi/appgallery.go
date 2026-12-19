package httpapi

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"app-grabber-backend/internal/appgallery"
)

func AppGalleryPreviewHandler(client appgallery.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		links := r.URL.Query()["url"]
		if len(links) != 1 {
			writeError(w, http.StatusBadRequest, "Передайте одну ссылку AppGallery в параметре url")
			return
		}
		preview, err := client.Preview(r.Context(), links[0])
		if r.Context().Err() != nil {
			return
		}
		if errors.Is(err, appgallery.ErrInvalidLink) {
			writeError(w, http.StatusBadRequest, "Некорректная ссылка на карточку AppGallery")
			return
		}
		if err != nil {
			log.Printf("get AppGallery preview: %v", err)
			writeError(w, http.StatusBadGateway, "Не удалось получить карточку из AppGallery")
			return
		}
		body, err := json.Marshal(preview)
		if err != nil {
			log.Printf("encode AppGallery preview: %v", err)
			writeError(w, http.StatusInternalServerError, "Не удалось сформировать ответ")
			return
		}
		writeJSON(w, http.StatusOK, body)
	}
}
