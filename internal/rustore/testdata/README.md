# HTML-карточки RuStore

Полные HTML-страницы сохранены 8 ноября 2026 года и сжаты gzip, как существующие
фикстуры Google Play. Тесты читают локальные снимки и не обращаются в сеть.

| Файл | Источник | Проверяемый случай |
| --- | --- | --- |
| `ru.ozon.app.android.html.gz` | https://www.rustore.ru/catalog/app/ru.ozon.app.android | Приложение с оценками, разработчик через ссылку на Organization |
| `org.telegram.messenger.web.html.gz` | https://www.rustore.ru/catalog/app/org.telegram.messenger.web | Целый рейтинг в HTML (`4,0`), разработчик через `#dev` |
| `com.unicostudio.braintest.html.gz` | https://www.rustore.ru/catalog/app/com.unicostudio.braintest | Игра с вложенной категорией |
| `mobi.avva.lider.html.gz` | https://www.rustore.ru/catalog/app/mobi.avva.lider | Нет оценок, нет aggregateRating |
| `com.gs.doubler.yourname.html.gz` | https://www.rustore.ru/catalog/app/com.gs.doubler.yourname | Второй пример без оценок |
| `com.example.calculatorKSA1211.html.gz` | https://www.rustore.ru/catalog/app/com.example.calculatorKSA1211 | Отклонение package name с заглавными буквами |

Ожидаемые рейтинги соответствуют видимой HTML-микроразметке карточек: значения
в JSON-LD этих же страниц иногда округлены иначе. При обновлении снимков
проверьте все ожидаемые поля в `parser_test.go`.

11 ноября 2026 сохранена `com.axlebolt.standoff2.unavailable.html.gz` со страницы https://www.rustore.ru/catalog/app/com.axlebolt.standoff2. Сервер возвращает HTTP 200, но страница содержит заглушку недоступного приложения, Offer/OutOfStock и кнопку HiddenAppRequestBtn «Узнать о появлении». Такой ответ должен давать app.ErrNotFound. Ошибки разбора обычной карточки остаются ErrInvalidPage.

`search.telegram.json` сохранён 11 ноября 2026 из `https://backapi.rustore.ru/applicationData/apps?query=telegram&pageNumber=0&pageSize=5` с заголовком `ruStoreVerCode: 1000`. В поиске используем только ID кандидатов. Полную карточку загружаем через существующий HTML-клиент.

19 декабря 2026 сохранена сокращённая [карточка Homescapes](https://www.rustore.ru/catalog/app/com.playrix.homescapes).
RuStore показывает сообщение о недоступности и кнопку «Узнать о появлении» в шапке.
В JSON-LD остались старые оценки и предложение InStock. Ожидаем `app.ErrNotFound`.

В сокращённой [карточке Dream Homescapes](https://www.rustore.ru/catalog/app/com.rollingpanda.dreamhomescapes.decorationgame)
от 19 декабря 2026 года шапка явно показывает «Нет оценок», хотя в JSON-LD указан рейтинг 3,6.
Для карточки используем видимое значение 0.
