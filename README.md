# App Grabber — backend

## Запуск

Нужны Docker Engine, Docker Compose и OpenSSL для создания секрета при первой настройке.

Первый запуск после клонирования:

```bash
cp .env.example .env
sed -i "s/^JWT_SECRET=.*/JWT_SECRET=$(openssl rand -hex 32)/" .env
docker compose up -d --build --wait
```

Если `.env` уже заполнен, достаточно последней команды. Compose запускает PostgreSQL, применяет миграции Goose и поднимает бэкенд. Повторять `export` не нужно. Секрет в `.env` сохраняется между запусками; файл исключён из Git и сборки образа.

Проверка:

```bash
docker compose ps -a
curl http://localhost:8080/health
```

Ожидается: `db` и `backend` — healthy, `migrate` — Exited (0), `/health` — `ok`. Пользователи сохраняются в PostgreSQL. Остановка: `docker compose down` (данные остаются).

Настройки, DBeaver и ручной запуск Go: [локальная БД](docs/database.md). Фронтенд пока запускается отдельно.

## Доступ к Google Play из России

Из России `play.google.com` блокируют по имени сайта (SNI), поэтому сервер соединяется
с `www.google.com` и просит в заголовке `Host` страницу `play.google.com` — VPN не нужен.
Если этот обход перестанет работать, укажите прокси. Настройки — в `.env` (образец в `.env.example`):

| Переменная | Что задаёт |
|------------|------------|
| `GP_PROXY_URL` | Прокси для запросов к Google: `http://ЛОГИН:ПАРОЛЬ@IP:ПОРТ`. Пусто — без прокси. |
| `GP_FRONT_HOST` | Хост вместо `play.google.com`, по умолчанию `www.google.com`. Пустое значение — ходить напрямую. |

Compose передаёт `.env` в контейнер бэкенда; после изменения перезапустите: `docker compose up -d --wait backend`.

## Swagger / OpenAPI

После запуска откройте http://localhost:8080/docs - интерактивная документация и примеры восьми полей.
Спецификация: http://localhost:8080/openapi.json или файл [docs/openapi.json](docs/openapi.json).
Пример карточки для моков: [docs/examples/app.json](docs/examples/app.json).

## API

Авторизация — только через HttpOnly-cookie `access_token`, которую устанавливает login и удаляет logout. JWT действует 2 часа по умолчанию (`JWT_TTL=2h`). Для локального HTTP используется `COOKIE_SECURE=false`; при HTTPS задайте `true`.

В Swagger выполните login, затем me: cookie отправляется автоматически. После logout ручка me возвращает 401. При запросах браузера к другому origin используйте `credentials: "include"`. Next.js должен передавать cookie в Go и заголовок `Set-Cookie` обратно браузеру. POST/PUT/DELETE требуют разрешённый `Origin` либо `Referer`; адрес фронта задаётся в `CORS_ORIGINS`.

| Метод | Путь | Что делает |
|-------|------|------------|
| GET | `/health` | Проверить, что сервер жив. |
| POST | `/api/auth/register` | Регистрация |
| POST | `/api/auth/login` | Вход |
| POST | `/api/auth/logout` | Удаление cookie, ответ 204. |
| GET | `/api/auth/me` | Профиль по cookie|
| GET | `/api/favorites?limit=20&offset=0` | Избранное пользователя; нужна авторизация. |
| PUT | `/api/favorites/{store}/{packageName}` | Добавить сохранённую карточку в избранное. |
| DELETE | `/api/favorites/{store}/{packageName}` | Удалить карточку из избранного. |
| GET | `/api/history?limit=20&offset=0` | История просмотров текущего пользователя; нужна авторизация. |
| GET | `/api/apps/{store}/{package_name}` | Карточка выбранного магазина (`google_play`, `rustore` или `apkpure`), отдельный кэш и запись просмотра. 404 при отсутствии, 502 при временной ошибке магазина. |
| GET | `/api/apps/{package_name}` | Свежая карточка из БД или Google Play; успешный GET записывается в историю. Переданный неверный JWT даёт 401. |
| GET | `/api/search?q=google chrome` | Поиск по словам в выбранных `stores`: до 5 карточек каждого магазина. По умолчанию Google Play. В `q` можно передать ссылку Google Play, RuStore или APKPure для получения одной карточки. |
| GET | `/api/appgallery/preview?url=…` | Предпросмотр карточки Huawei AppGallery по ссылке. |

По package name свежая карточка возвращается из PostgreSQL без повторного парсинга. Срок актуальности — `APP_CACHE_TTL` (по умолчанию `24h`, `0` отключает чтение кеша). Отсутствующая или устаревшая карточка получается из выбранного магазина и сохраняется без дублей. Старый маршрут без магазина по-прежнему использует Google Play.

Поиск по словам (`/api/search?q=...`) сначала выполняет полнотекстовый поиск (FTS) в PostgreSQL среди карточек, сохранённых не позднее `APP_SEARCH_TTL` (по умолчанию `168h` / 7 дней, `0` отключает локальный поиск). Если найден хотя бы один результат, он возвращается мгновенно без обращения к магазину. Если в базе ничего не найдено, поиск выполняется в выбранном магазине, а новые карточки сохраняются с поисковым вектором в БД. Ошибки чтения кеша и сохранения карточки возвращают 500.

### Поля карточки Google Play, RuStore и APKPure

Карточка, выдача поиска, сравнение, история и избранное используют одну модель. Все ключи присутствуют в JSON. Если магазин скрыл поле или его не удалось разобрать, значение равно `null`. Число 0 означает известный ноль.

```json
{
  "package_name": "com.uchi.app",
  "store_url": "https://play.google.com/store/apps/details?id=com.uchi.app&hl=ru",
  "name": "Учи.ру",
  "developer": "ООО \"Учи.ру\"",
  "icon_url": "https://play-lh.googleusercontent.com/example-icon",
  "category": "Образование",
  "rating": 4.2,
  "age_rating": "3+",
  "screenshots": [
    "https://play-lh.googleusercontent.com/example-screenshot"
  ],
  "developer_email": "support.mobile@uchi.ru",
  "updated_at": "2026-10-02",
  "version": "1.102",
  "size_bytes": null,
  "size_precision": null,
  "ratings_count": 95598,
  "downloads": {
    "value": 10000000,
    "precision": "at_least"
  },
  "category_id": "education",
  "category_original": "Образование",
  "age_group": "family",
  "age_rating_original": "3+"
}
```

| Поле | Правило |
| --- | --- |
| `screenshots` | HTTPS-ссылки на CDN в порядке магазина, без дублей и распознанных постеров видео. |
| `developer_email` | Публичный адрес поддержки приложения или разработчика. У APKPure часто отсутствует. |
| `updated_at` | Дата обновления версии в формате `YYYY-MM-DD`. Временные метки приводятся к UTC. Для APKPure используем дату публикации текущего релиза, если даты изменения нет. |
| `version` | Строка без преобразования в число. Google Play может не указывать единую версию для всех устройств. |
| `size_bytes` | Размер сборки в байтах. `size_precision` равен `exact` для числа байт и `approximate` для округлённого размера (1 MB = 1 048 576 байт). У Google Play единый размер не определён. |
| `ratings_count` | Число поставленных оценок. Количество текстовых отзывов для этого поля не используется. |
| `downloads` | `value` и `precision`. Google Play показывает нижнюю границу установок (`at_least`). В RuStore «до 1 тыс» даёт `at_most`, «20 млн +» — `at_least`, число без сокращений — `exact`. Счётчик загрузок APKPure считаем приблизительным (`approximate`). |

Для сравнения категорий используйте `category_id`, если он известен у обеих карточек. «Путешествия и места» и «Travel & Local» получают один ID `travel_and_local` и одинаковое русское значение `category`. Исходная строка остаётся в `category_original`. Для неизвестной категории ID равен `null`, подпись сохраняется.

Значение `age_rating` остаётся меткой для показа, `age_rating_original` содержит исходный текст. Поле `age_group` позволяет грубо сопоставить аудиторию (`family`, `teen`, `mature`). Например, `Everyone` и `3+` входят в `family`, но конкретные ограничения определяет каждый магазин.

Перед запуском обновлённого сервера примените все миграции, включая `00008_seed_apkpure.sql`.

## Структура

```
cmd/server/main.go        HTTP-сервер: роуты, JSON-ответы, CORS
internal/model/app.go     Структура App — формат ответа фронтенду
Makefile                  Короткие команды: run, test, build
Dockerfile                Сборка образа
```

## На хакатон

- Получение данных из Google Play (клиент + парсер) в `internal/googleplay/`
- Сохранить настоящие страницы 10–20 приложений в `testdata/` и написать тесты на них
- Ошибки: неверный ID → 400, приложение не найдено → 404

### Карточки отдельных магазинов и ссылки

- `GET /api/apps/google_play/org.telegram.messenger`
- `GET /api/apps/rustore/org.telegram.messenger.web`
- `GET /api/search?q=https%3A%2F%2Fwww.rustore.ru%2Fcatalog%2Fapp%2Fru.ivi.client`

Магазин определяется по ссылке. Для RuStore поддерживаются современные `www.rustore.ru/catalog/app/...`, `rustore.ru/catalog/app/...` и старые `apps.rustore.ru/app/...`. Package name сохраняет регистр. Обычная строка в `/api/search` ищет в выбранных `stores`.

Фронт может независимо загружать карточки Google Play, RuStore и APKPure для вкладок и сравнения. `GET /api/compare` возвращает сохранённый список сравнения пользователя, а `/api/compare/favorites` работает с избранными наборами.

### Поиск в нескольких магазинах

```http
GET /api/search?q=telegram&stores=rustore
GET /api/search?q=telegram&stores=google_play,rustore
```

Параметр `stores` — один список через запятую, по умолчанию `google_play`. Доступны `google_play` и `rustore`. Пустой список, неизвестный магазин и повторы дают 400. Для ссылок магазин определяется из URL.

Ответ содержит прежние `query` и `results`. У каждой карточки добавлен массив `stores` с объектами `store`, `status` и подтверждённым `package_name`. Значок магазина можно показывать при `status=ok`. При таймауте, ошибке или отсутствии пробного ID второй магазин остаётся `unknown`, поскольку приложение может иметь другой ID. `not_found` в контракте зарезервирован для заранее известного соответствия ID.

Поиск проверяет выбранные магазины параллельно, используя отдельные кэш и полнотекстовый поиск PostgreSQL. Если внешний поиск необходим, RuStore JSON API возвращает ID кандидатов, затем существующий HTML-парсер получает полные карточки. Формат JSON API проверяется, размер ответа ограничен, редиректы отклоняются.

Возвращается до 5 карточек каждого магазина, до 10 суммарно. При совпадении package name карточка одна, данные берутся из первого выбранного магазина с таким результатом. Разные ID остаются отдельными карточками. Дополнительные проверки того же ID в других магазинах имеют общий срок 2 секунды и до 4 одновременных запросов. Они используют кэш карточек `APP_CACHE_TTL`; поисковая выдача использует `APP_SEARCH_TTL`.

Поле `sources` содержит `store` и `status` (`ok` либо `unavailable`) для каждого выбранного текстового поиска. Отказ одного источника сохраняет результат второго с HTTP 200, даже когда успешный поиск пуст. При отказе всех источников возвращается 502. Ошибки PostgreSQL возвращают 500.

### Карточки APKPure

Перед запуском примените миграции Goose, включая `00008_seed_apkpure.sql`.

```http
GET /api/search?q=https%3A%2F%2Fapkpure.com%2Ftelegram%2Forg.telegram.messenger
GET /api/apps/apkpure/org.telegram.messenger
```

Поддерживаются ссылки на карточки `apkpure.com` и `apkpure.net`, включая ссылки с языковым префиксом и формат `/p/{package_name}`. Прямая ручка возвращает обычный объект приложения. В результате поиска по ссылке `stores` содержит `apkpure` со статусом `ok`. Оценка APKPure приводится к шкале 0–5.

При отсутствии карточки поиск по ссылке возвращает `200` с пустым `results`, а прямой запрос возвращает `404`. Ошибка APKPure даёт `502` на обоих маршрутах.

### Предпросмотр AppGallery

```http
GET /api/appgallery/preview?url=https%3A%2F%2Fappgallery.huawei.com%2Fapp%2FC110741745
```

Ручка возвращает `app_id`, `name`, `icon_url` и `store_url`. `app_id` — идентификатор Huawei, например `C110741745`. `store_url` открывает оригинал карточки в AppGallery.

Поддерживаются ссылки с `/app/C…`, `/#/app/C…` и `/marketshare/app/C…`. Передавайте ссылку целиком в `url` через `URLSearchParams`, чтобы в старом формате `#` дошёл до сервера. Некорректная ссылка даёт `400`, недоступность AppGallery или отсутствие метаданных предпросмотра — `502`.
