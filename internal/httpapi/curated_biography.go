package httpapi

import (
	"strings"

	"github.com/steria-team/steria/internal/pictures"
)

// Only explicitly verified architecture studios are supported by this path.
// Other organizations still go through the existing personal-name checks;
// a request for an arbitrary organization cannot trigger new paid content.
func curatedBiography(name string) *pictures.Biography {
	if strings.EqualFold(strings.TrimSpace(name), "Горпроект") {
		return &pictures.Biography{
			FullName: "Горпроект (проектный институт)",
			Text:     "Горпроект — российская проектная компания, основанная в 2002 году. Занимается архитектурным, конструктивным и инженерным проектированием сложных объектов, в том числе высотных зданий. Архитектурную концепцию Лахта Центра компания разработала совместно с RMJM; как генеральный проектировщик подготовила проектную и рабочую документацию. Среди других её проектов — башни «Эволюция» и «Федерация» в Москва-Сити.",
			Sources:  []string{"https://gorproject.ru/about-us/", "https://gorproject.ru/projects/lakhta-center/", "https://gorproject.ru/news/gorproekt-voshyol-v-chetvyorku-genproektirovshhikov-kotoryh-chashhe-vsego-vybirayut-developery/"},
		}
	}
	if !strings.EqualFold(strings.TrimSpace(name), "RMJM") {
		return nil
	}
	return &pictures.Biography{
		FullName: "RMJM (архитектурное бюро)",
		Text:     "RMJM — международное архитектурное бюро, основанное в 1956 году Робертом Мэттью и Стирратом Джонсоном-Маршаллом. Среди его работ — здание парламента Шотландии совместно с Энриком Миральесом и Олимпийский конференц-центр Пекина. Архитектурная концепция Лахта Центра разработана совместно с Горпроектом, который также подготовил проектную и рабочую документацию.",
		Sources: []string{
			"https://rmjm.com/about/our-history/",
			"https://rmjm.com/portfolio/lakhta-center-russia/",
			"https://gorproject.ru/projects/lakhta-center/",
			"https://gorproject.ru/en/news/emporis-skyscraper-award-goes-to-lakhta-center-in-st-petersburg/",
		},
	}
}
