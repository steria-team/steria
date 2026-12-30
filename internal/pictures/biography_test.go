package pictures

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

// writer answers instead of Yandex.
type writer struct {
	Studio
	answer string
	cited  []string
	err    error
	asked  []string
}

func (writer *writer) Research(_ context.Context, prompt string) (string, []string, error) {
	writer.asked = append(writer.asked, prompt)
	return writer.answer, writer.cited, writer.err
}

const suzor = `{"found":true,"full_name":"Павел Юльевич Сюзор","years":"1844–1919","sources":["https://a.example/made-up","https://a.example/suzor","javascript:x"],
	"text":"Русский архитектор и преподаватель, выпускник Академии художеств [1]. Построил в Петербурге больше шестидесяти домов, самый известный — дом компании «Зингер»."}`

func biographer(test *testing.T, studio Studio, dir string, perDay int) *Biographer {
	test.Helper()
	service, err := NewService(dir, Cities["spb"], studio, 5)
	if err != nil {
		test.Fatal(err)
	}
	result, err := NewBiographer(service, perDay)
	if err != nil {
		test.Fatal(err)
	}
	result.mentions = func(_ context.Context, address, word string) bool {
		return !strings.Contains(address, "made-up") && word != ""
	}
	return result
}

func finish(test *testing.T, biographer *Biographer, name string, works ...houses.House) (*Biography, Status) {
	test.Helper()
	for range 500 {
		found, status, err := biographer.Look(name, works)
		if err != nil {
			test.Fatal(err)
		}
		if status != Drawing {
			return found, status
		}
		time.Sleep(time.Millisecond)
	}
	test.Fatal("still writing")
	return nil, Failed
}

func TestBiography(test *testing.T) {
	dir := test.TempDir()
	studio := &writer{answer: suzor}
	service := biographer(test, studio, dir, 1)
	works := []houses.House{{Address: "Улица, дом 1"}, {Address: "Невский проспект, дом 28", Name: "Дом Зингера"}}
	if _, status, _ := service.Look("Сюзор П. Ю.", nil); status != Absent {
		test.Fatalf("got %d before the start", status)
	}
	if _, status, err := service.Start("Сюзор П. Ю.", works, false); status != Drawing || err != nil {
		test.Fatalf("got %d, %v", status, err)
	}
	found, status := finish(test, service, "П. Ю. Сюзор")
	if status != Ready || found.Years != "1844–1919" || strings.Contains(found.Text, "[") ||
		len(found.Sources) != 1 || found.Sources[0] != "https://a.example/suzor" {
		test.Fatalf("got %d, %+v", status, found)
	}
	if !strings.Contains(studio.asked[0], "Работы") && !strings.Contains(studio.asked[0], "- Дом Зингера, Невский проспект, дом 28\n- Улица") {
		test.Errorf("the works are missing: %s", studio.asked[0])
	}
	if stats := service.drawings.Stats(true); stats.Drawn != 0 || stats.Failed != 0 || stats.Costs.Spent < researchCost {
		test.Errorf("unexpected statistics %+v", stats)
	}

	// Kept after a restart and a reset of the drawings, together with the limit.
	service = biographer(test, studio, dir, 1)
	if _, err := service.drawings.Reset(); err != nil {
		test.Fatal(err)
	}
	if _, status, _ := service.Start("Сюзор П. Ю.", works, false); status != Ready || len(studio.asked) != 1 {
		test.Errorf("got %d after %d requests", status, len(studio.asked))
	}
	if _, status, _ := service.Start("Лидваль Ф. И.", works, false); status != Limited {
		test.Errorf("got %d over the limit", status)
	}
	if _, status, _ := service.Start("Лидваль Ф. И.", works, true); status != Drawing {
		test.Errorf("got %d for the owner", status)
	}
	// The answer is about somebody else.
	if _, status := finish(test, service, "Лидваль Ф. И."); status != Unknown {
		test.Errorf("got %d for another person", status)
	}
}

func TestSingleWorkBiography(test *testing.T) {
	const name = "Сюзор П. Ю."
	const short = `{"found":true,"full_name":"Павел Юльевич Сюзор","text":"Петербургский архитектор, построивший дом компании «Зингер».","sources":["https://a.example/suzor"]}`
	works := []houses.House{{Address: "Невский проспект, дом 28", Name: "Дом Зингера"}}
	for _, check := range []struct {
		name   string
		answer string
		works  []houses.House
		want   Status
	}{
		{"one work", short, works, Ready},
		{"multiple works", short, append(slices.Clone(works), houses.House{Address: "Улица, дом 1"}), Unknown},
		{"other person", strings.Replace(short, "Павел Юльевич", "Иван Иванович", 1), works, Unknown},
		{"no verified source", strings.Replace(short, "/suzor", "/made-up", 1), works, Unknown},
		{"unknown", `{"found":false}`, works, Unknown},
	} {
		test.Run(check.name, func(test *testing.T) {
			studio := &writer{answer: check.answer}
			service := biographer(test, studio, test.TempDir(), 1)
			if _, status, err := service.Start(name, check.works, false); status != Drawing || err != nil {
				test.Fatalf("start: %v, %v", status, err)
			}
			found, status := finish(test, service, name, check.works...)
			if status != check.want || (found != nil) != (check.want == Ready) {
				test.Fatalf("got %v, %+v; want %v", status, found, check.want)
			}
			if len(check.works) == 1 && !strings.Contains(studio.asked[0], "В базе только одно здание") {
				test.Error("prompt did not account for the single work")
			}
		})
	}
}

func TestSingleWorkBiographyRetry(test *testing.T) {
	const name = "Сюзор П. Ю."
	studio := &writer{answer: `{"found":false}`}
	service := biographer(test, studio, test.TempDir(), 1)
	works := []houses.House{{Address: "Невский проспект, дом 28", Name: "Дом Зингера"}}
	// A previously cached failure must not hide a single-work biography for
	// another 60 days. A GET only returns Absent; it never spends quota.
	old := biographyRecord{Name: name, At: service.drawings.now(), Reason: "мало сведений"}
	data, err := json.Marshal(old)
	if err != nil {
		test.Fatal(err)
	}
	if err := os.WriteFile(service.path(name), data, 0o644); err != nil {
		test.Fatal(err)
	}
	if _, status, _ := service.Look(name, nil); status != Unknown {
		test.Errorf("old multi-work record: got %v", status)
	}
	if _, status, _ := service.Look(name, works); status != Absent || len(studio.asked) != 0 {
		test.Fatalf("old single-work record: got %v after %d searches", status, len(studio.asked))
	}
	if _, status, err := service.Start(name, works, false); status != Drawing || err != nil {
		test.Fatalf("start: %v, %v", status, err)
	}
	if _, status := finish(test, service, name, works...); status != Unknown {
		test.Errorf("still unknown: got %v", status)
	}
	if _, status, _ := service.Start(name, works, false); status != Unknown || len(studio.asked) != 1 {
		test.Errorf("new cached failure: got %v after %d searches", status, len(studio.asked))
	}
}

func TestNoBiography(test *testing.T) {
	for name, studio := range map[string]*writer{
		"no sources": {answer: strings.Replace(suzor, "https://a.example/suzor", "https://a.example/made-up-2", 1)},
		"not found":  {answer: `{"found":false}`},
	} {
		service := biographer(test, studio, test.TempDir(), 5)
		service.Start("Сюзор П. Ю.", nil, false)
		if found, status := finish(test, service, "Сюзор П. Ю."); status != Unknown || found != nil {
			test.Errorf("%s: got %d", name, status)
		}
		later := time.Now().Add(unknownFor + time.Hour)
		service.drawings.now = func() time.Time { return later }
		if _, status, _ := service.Look("Сюзор П. Ю.", nil); status != Absent {
			test.Errorf("%s: got %d after a long time", name, status)
		}
	}
	service := biographer(test, &writer{answer: "нет"}, test.TempDir(), 5)
	service.Start("Сюзор П. Ю.", nil, false)
	if _, status := finish(test, service, "Сюзор П. Ю."); status != Failed {
		test.Errorf("got %d for a wrong answer", status)
	}
	if files, _ := os.ReadDir(service.dir); len(files) != 1 {
		test.Errorf("a failure was saved: %v", files)
	}
}

func TestPerson(test *testing.T) {
	for _, name := range []string{"Иванов", "Ленпроект", "АМ Студия 44", "АМ Герасимов и партнёры", "АМ Гаврилов В. А.", "RMJM", "АБ Слои"} {
		if _, ok := personOf(name); ok {
			test.Errorf("%s is not a person", name)
		}
	}
	for _, check := range []struct {
		name, full string
		same       bool
	}{
		{"Сюзор П. Ю.", "Сюзор Павел Юльевич", true},
		{"Гоген А. И. фон", "Александр Иванович фон Гоген", true},
		{"Косяков Вас. А.", "Василий Антонович Косяков", true},
		{"Косяков Вас. А.", "Владимир Антонович Косяков", false},
		{"Бенуа Л. Н.", "Николай Леонтьевич Бенуа", false},
		{"Иванов А. В.", "Александр Петрович Иванов", false},
		{"Кваренги Дж.", "Джакомо Кваренги", true},
		{"Руска Л. И.", "Луиджи Руска", true},
		{"Растрелли Ф.-Б.", "Бартоломео Франческо Растрелли", true},
		{"Тома де Томон Ж.-Ф.", "Жан-Франсуа Тома де Томон", true},
		{"Гребёнка Н. П.", "Николай Петрович Гребенка", true},
		{"Сюзор П. Ю.", "", false},
	} {
		person, ok := personOf(check.name)
		if !ok || person.is(check.full) != check.same {
			test.Errorf("%s and %s: want %t, person %+v", check.name, check.full, check.same, person)
		}
	}
}

func TestPageMentions(test *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/utf8":
			writer.Write([]byte("<p>Шрётер Виктор"))
		case "/1251":
			// «Шрётер» in Windows-1251.
			writer.Write([]byte{'<', 'p', '>', 0xD8, 0xF0, 0xB8, 0xF2, 0xE5, 0xF0})
		case "/other":
			writer.Write([]byte("Иванов"))
		default:
			writer.WriteHeader(404)
			writer.Write([]byte("Шретер"))
		}
	}))
	defer server.Close()
	mentions := pageMentions(server.Client())
	for path, want := range map[string]bool{"/utf8": true, "/1251": true, "/other": false, "/none": false} {
		if got := mentions(test.Context(), server.URL+path, "шретер"); got != want {
			test.Errorf("%s: got %t", path, got)
		}
	}
	// The real client stays out of the network of the server.
	if pageMentions(publicClient())(test.Context(), server.URL+"/utf8", "шретер") {
		test.Error("an inner address was loaded")
	}
}

func TestBiographyRecord(test *testing.T) {
	data, _ := json.Marshal(Biography{FullName: "А", Text: "Б", Sources: []string{}})
	if string(data) != `{"full_name":"А","text":"Б","sources":[]}` {
		test.Errorf("got %s", data)
	}
	if got := shortenToSentence("Раз два. Три четыре.", 12); got != "Раз два." {
		test.Errorf("got %q", got)
	}
}
