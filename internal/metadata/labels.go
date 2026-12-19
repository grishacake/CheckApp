// Package metadata normalizes optional store fields without making them
// prerequisites for returning the primary card.
package metadata

import (
	"strings"

	"app-grabber-backend/internal/model"
)

type category struct {
	id, label string
}

// Only explicit aliases are equivalent. A new store label stays visible as is.
var categories = func() map[string]category {
	m := make(map[string]category)
	add := func(id, label string, aliases ...string) {
		for _, alias := range append(aliases, label) {
			m[key(alias)] = category{id, label}
		}
	}
	add("travel_and_local", "Путешествия и места", "Travel & Local", "Travel and Local", "Путешествия")
	add("communication", "Связь", "Communication", "Общение")
	add("tools", "Инструменты", "Tools", "Полезные инструменты")
	add("education", "Образование", "Education")
	add("finance", "Финансы", "Finance")
	add("shopping", "Покупки", "Shopping")
	add("social", "Социальные", "Social", "Социальные сети")
	add("music_and_audio", "Музыка и аудио", "Music & Audio")
	add("video_players", "Видеоплееры и редакторы", "Video Players & Editors")
	add("entertainment", "Развлечения", "Entertainment")
	add("productivity", "Работа", "Productivity", "Продуктивность")
	add("business", "Бизнес", "Business")
	add("auto_and_vehicles", "Автомобили и транспорт", "Auto & Vehicles")
	add("maps_and_navigation", "Карты и навигация", "Maps & Navigation")
	add("food_and_drink", "Еда и напитки", "Food & Drink")
	add("health_and_fitness", "Здоровье и фитнес", "Health & Fitness")
	add("medical", "Медицина", "Medical")
	add("books_and_reference", "Книги и справочники", "Books & Reference")
	add("news_and_magazines", "Новости и журналы", "News & Magazines")
	add("lifestyle", "Стиль жизни", "Lifestyle")
	add("photography", "Фотография", "Photography")
	add("personalization", "Персонализация", "Personalization")
	add("weather", "Погода", "Weather")
	add("sports", "Спорт", "Sports")
	add("art_and_design", "Искусство и дизайн", "Art & Design")
	add("house_and_home", "Дом и интерьер", "House & Home")
	add("beauty", "Красота", "Beauty")
	add("comics", "Комиксы", "Comics")
	add("dating", "Знакомства", "Dating")
	add("events", "Мероприятия", "Events")
	add("parenting", "Материнство и детство", "Parenting")
	add("libraries_and_demo", "Библиотеки и демоверсии", "Libraries & Demo")
	add("action", "Экшен", "Action")
	add("adventure", "Приключения", "Adventure")
	add("puzzle", "Головоломки", "Puzzle")
	add("trivia", "Викторины", "Trivia")
	add("arcade", "Аркады", "Arcade")
	add("board", "Настольные игры", "Board")
	add("card", "Карточные игры", "Card")
	add("casual", "Казуальные", "Casual")
	add("educational", "Обучающие игры", "Educational")
	add("racing", "Гонки", "Racing")
	add("role_playing", "Ролевые игры", "Role Playing")
	add("simulation", "Симуляторы", "Simulation")
	add("strategy", "Стратегии", "Strategy")
	add("word", "Словесные игры", "Word")
	return m
}()

func key(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// NormalizeLabels preserves the source labels even when the display text changes.
func NormalizeLabels(card *model.App) {
	if card.CategoryOriginal == nil {
		card.CategoryOriginal = Text(card.Category)
	}
	if cat, ok := categories[key(card.Category)]; ok {
		card.Category, card.CategoryID = cat.label, &cat.id
	}
	if card.AgeRatingOriginal == nil {
		card.AgeRatingOriginal = Text(card.AgeRating)
	}
	// These are broad audience groups, not conversions between rating systems.
	switch key(card.AgeRating) {
	case "0+", "3+", "6+", "7+", "everyone", "для всех":
		card.AgeGroup = Text("family")
	case "10+", "12+", "13+", "everyone 10+", "teen", "для подростков":
		card.AgeGroup = Text("teen")
	case "16+", "17+", "18+", "mature 17+", "adults only 18+":
		card.AgeGroup = Text("mature")
	}
}
