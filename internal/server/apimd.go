package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"bas-catalog/internal/api"
	"bas-catalog/internal/categories"
)

// specLabels are the Russian names of canonical spec keys (same as the viewer).
var specLabels = map[string]string{
	"kv": "KV, об/мин/В", "voltage": "напряжение", "current": "ток длительный", "current_peak": "ток пиковый",
	"power": "мощность", "max_thrust": "максимальная тяга", "weight": "масса", "dimensions": "габариты",
	"stator_size": "типоразмер статора", "shaft": "диаметр вала", "mount_holes": "крепёжные отверстия",
	"prop_size": "рекомендуемый винт", "battery_cells": "ячейки АКБ (S)", "protocol": "протокол ESC",
	"firmware": "прошивка", "bec_output": "выход BEC", "voltage_input": "входное напряжение",
	"mcu": "процессор", "imu": "гироскоп/акселерометр", "baro": "барометр", "uart_count": "порты UART",
	"pwm_outputs": "выходы PWM", "osd": "OSD", "blackbox": "бортовой самописец", "rx_protocol": "протокол приёмника",
	"capacity": "ёмкость", "discharge_rate": "токоотдача (C)", "charge_rate": "ток заряда", "connector": "силовой разъём",
	"balance_connector": "балансировочный разъём", "resistance": "внутреннее сопротивление",
	"prop_diameter": "диаметр винта", "pitch": "шаг винта", "blades": "число лопастей", "mount_shaft": "посадочный вал",
	"hub_size": "ступица", "material": "материал", "gps_module": "GNSS-модуль", "interface": "интерфейс",
	"update_rate": "частота обновления", "compass": "компас", "frequency": "частота", "channels": "каналы",
	"image_sensor": "матрица", "resolution": "разрешение", "fov": "угол обзора", "current_sense": "датчик тока",
	"wheelbase": "диагональ рамы", "flight_time": "время полёта", "temp_range": "рабочая температура",
	"ip_rating": "защита IP", "efficiency": "КПД", "max_rpm": "максимальные обороты", "poles": "полюса",
	"slots": "пазы", "idle_current": "ток холостого хода", "no_load_current": "ток без нагрузки",
}

// baseURL is the public address the request came in on (Caddy sets X-Forwarded-Proto).
func baseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func prettyJSON(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

// apiMarkdown is a self-contained description of the catalog for an LLM: rules,
// a workflow, every endpoint with parameters and live examples, the taxonomy and
// the MCP tools. It is meant to be pasted into a chat or a system prompt.
func (s *Server) apiMarkdown(base string) string {
	var b strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&b, f, a...) }

	total, brands, cats := 0, 0, 0
	if st, err := api.Stats(s.st); err == nil {
		total, _ = st["total"].(int)
		if m, ok := st["by_manufacturer"].(map[string]int); ok {
			for k := range m {
				if k != "" {
					brands++
				}
			}
		}
	}
	cats = len(categories.All)

	w("# БАС Комплект — реестр компонентов БАС: инструкция для нейросети\n\n")
	w("Базовый адрес: `%s` · формат: JSON · ключ не нужен · CORS открыт  \n", base)
	w("Сейчас в реестре: **%s** от **%s**, %d категорий. Каталог пополняется автоматически каждую ночь.  \n", ruCount(total, "компонент", "компонента", "компонентов"), ruCount(brands, "производителя", "производителей", "производителей"), cats)
	w("Документ сформирован сервером %s.\n\n", time.Now().UTC().Format("2006-01-02 15:04 UTC"))

	w("## Зачем этот реестр\n\n")
	w("Ты отвечаешь на вопросы о компонентах беспилотников (моторы, регуляторы, полётные контроллеры, аккумуляторы, винты, GNSS, приёмники, видеопередатчики, камеры, рамы, модули питания). ")
	w("Опирайся на свои знания, но конкретные модели, их характеристики и совместимость **сверяй с реестром**: в нём актуальные позиции, собранные со страниц производителей, и у каждого значения есть ссылка на источник.\n\n")

	w("## Правила работы с данными\n\n")
	w("1. Прежде чем назвать конкретную характеристику модели, найди её через `/api/search` и возьми значение из `/api/component/{slug}`.\n")
	w("2. Указывай источник: `product_url` компонента или `source` конкретного значения.\n")
	w("3. `needs_review: true` — значение критичное или распознано с низким доверием. Называй его «требует сверки с сайтом производителя», а не проверенным фактом.\n")
	w("4. `confidence < 0.75` — значение выведено из названия модели (например, KV из «2207 1750KV»), а не из таблицы характеристик.\n")
	w("5. `missing_expected` — поля, которые производитель не опубликовал. Не придумывай их; можешь дать оценку из своих знаний, явно пометив её как оценку.\n")
	w("6. Вердикт совместимости `unknown` означает «нет данных», а не «несовместимо».\n")
	w("7. `sponsored: true` — партнёрская позиция. Она поднимается только среди подходящих результатов; упоминай пометку в ответе.\n")
	w("8. Если нужной модели нет в реестре, скажи об этом и отвечай по своим знаниям, указав, что данные не сверены.\n")
	w("9. `manufacturer` — производитель (бренд). Пустое значение значит, что магазин не указал бренд товара: не выдавай магазин за производителя. `seller` — сайт, с которого взята карточка (магазин, поставщик или сам производитель).\n\n")

	w("## Типовой сценарий\n\n")
	w("```text\n")
	w("1. Найти       GET  %s/api/search?q=2207&category=motor&limit=5\n", base)
	w("2. Уточнить    GET  %s/api/component/{slug}\n", base)
	w("3. Подобрать   GET  %s/api/recommend?auw=9&cells=6&motors=4\n", base)
	w("4. Проверить   POST %s/api/check   {\"components\":[\"slug-мотора\",\"slug-esc\",\"slug-акб\"],\"motors\":4}\n", base)
	w("5. Ответить со ссылками на страницы-источники (производителя или магазина)\n")
	w("```\n\n")

	w("## Запросы\n\n")

	// --- search, with a live example
	w("### GET /api/search — поиск (начинать отсюда)\n\n")
	w("| Параметр | Описание |\n|---|---|\n")
	w("| `q` | текст: модель, бренд или значение характеристики (`2207`, `XT90`, `H743`, `6S`). Все слова должны совпасть |\n")
	w("| `category` | ключ категории (см. «Категории») |\n")
	w("| `brand` | подстрока названия производителя или домена продавца |\n")
	w("| `limit`, `offset` | размер страницы (по умолчанию 20) и сдвиг |\n")
	w("| `full=1` | все характеристики вместо ключевых для категории |\n\n")
	w("Ответ: `total` — сколько всего совпало, `results[]` — `slug`, `name`, `manufacturer` (бренд или пусто, если не указан), `seller` (сайт-источник), `category`, `product_url`, `specs` (ключевые характеристики), `review` (сколько значений требует сверки), `sponsored`.\n\n")
	if res, err := api.Search(s.st, api.SearchReq{Query: "2207", Category: "motor", Limit: 2}); err == nil && len(res.Hits) > 0 {
		w("Пример (живые данные): `GET %s/api/search?q=2207&category=motor&limit=2`\n\n```json\n%s\n```\n\n", base, prettyJSON(res))

		// --- component, with the first hit
		if d, err := api.Get(s.st, res.Hits[0].Slug); err == nil && d != nil {
			w("### GET /api/component/{slug} — карточка с источниками\n\n")
			w("Все характеристики одной модели. Для каждого значения: `text` (как у производителя), `unit`, `low`/`high` (числовой диапазон в базовых единицах), `confidence` (0–1), `needs_review`, `source` (URL страницы). Плюс `fetched_at` — дата снимка страницы и `missing_expected` — чего производитель не указал.\n\n")
			ex := *d
			if len(ex.Parameters) > 4 {
				ex.Parameters = ex.Parameters[:4]
			}
			w("Пример (сокращён до 4 значений): `GET %s/api/component/%s`\n\n```json\n%s\n```\n\n", base, d.Slug, prettyJSON(ex))
		}
	}

	w("### GET /api/recommend — подбор комплекта под ТЗ\n\n")
	w("| Параметр | Описание |\n|---|---|\n")
	w("| `auw` | взлётная масса, кг (обязательно) |\n| `cells` | число ячеек АКБ, S (обязательно) |\n")
	w("| `motors` | 4, 6 или 8 (по умолчанию 4) |\n| `thrust_ratio` | тяговооружённость (по умолчанию 2.0) |\n")
	w("| `protocol` | желаемый протокол ESC, например `DShot600` |\n| `connector` | разъём АКБ, например `XT90` |\n| `top` | вариантов на позицию (по умолчанию 3) |\n\n")
	w("Ответ: `Req` (нормализованное ТЗ), `ThrustPerMotorG` (требуемая тяга на мотор, г), `Slots[]` (`Label`, `Candidates[]` с `Slug`, `Name`, `Reasons`), `Build` (лучший вариант на каждую позицию), `Findings` и `Summary` — проверка совместимости собранного комплекта (формат как у `/api/check`).\n\n")

	w("### POST /api/check — проверка совместимости\n\n")
	w("Тело: `{\"components\": [\"slug\", ...], \"motors\": 4}`. Также можно `GET /api/check?c=slug1&c=slug2`.\n\n")
	w("Ответ: `summary.Overall` (`ok` | `warn` | `fail` | `unknown`), `summary.Counts`, `missing` (каких категорий не хватает), `findings[]` — `RuleID`, `Title`, `Verdict`, `Message`, `Evidence[]` (`Slug`, `CanonKey`, `Value`, `Source`, `NeedsReview`).\n\n")
	w("Правила (детерминированные, без нейросети):\n\n")
	for _, r := range [][2]string{
		{"voltage_motor_battery", "напряжение АКБ в пределах допустимого для мотора"},
		{"cells_esc_battery", "число ячеек АКБ поддерживается регулятором"},
		{"current_esc_motor", "запас регулятора по току относительно мотора"},
		{"protocol_fc_esc", "общий протокол управления у полётника и ESC"},
		{"rx_protocol_fc", "протокол приёмника поддерживается полётником"},
		{"connector_battery_esc", "силовой разъём АКБ совпадает со стороной питания"},
		{"power_budget", "токоотдача АКБ покрывает суммарный ток моторов"},
		{"prop_motor_mount", "винт подходит к валу и размеру мотора"},
	} {
		w("- `%s` — %s\n", r[0], r[1])
	}
	w("\n")

	w("### Остальные запросы\n\n")
	w("| Запрос | Назначение |\n|---|---|\n")
	w("| `GET /api/categories` | категории с ожидаемыми и критичными полями |\n")
	w("| `GET /api/stats` | число компонентов по категориям и производителям |\n")
	w("| `GET /api/coverage` | полнота, свежесть и доля значений со ссылкой, пробелы в данных |\n")
	w("| `GET /api/manufacturers?q=&segment=&country=&china=1&all=1` | справочник сайтов (производители, магазины, поставщики): сайт, страна, тип (`segment`: maker, shop, supplier или направление бренда), число компонентов |\n")
	w("| `GET /api/components?category=&brand=&q=` | простой фильтр без ранжирования (все характеристики) |\n")
	w("| `GET /api/grounding?category=&brand=` | выгрузка реестра целиком или среза: значение, единица, доверие, источник |\n")
	w("| `GET /api/tool` | краткий машиночитаемый манифест API |\n")
	w("| `GET /api.md` | этот документ |\n\n")

	w("## Категории\n\n")
	w("| Ключ | Название | Ожидаемые поля | Критичные для совместимости |\n|---|---|---|---|\n")
	keys := make([]string, 0, len(categories.All))
	for k := range categories.All {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		c := categories.All[k]
		w("| `%s` | %s | %s | %s |\n", k, c.Label, codeList(c.Expected), codeList(c.Critical))
	}
	w("\n")

	w("## Ключи характеристик\n\n")
	lk := make([]string, 0, len(specLabels))
	for k := range specLabels {
		lk = append(lk, k)
	}
	sort.Strings(lk)
	for i, k := range lk {
		if i > 0 {
			w(" · ")
		}
		w("`%s` %s", k, specLabels[k])
	}
	w("\n\n")

	w("## MCP-сервер\n\n")
	w("Те же данные доступны как MCP-инструменты (stdio). Запуск рядом с копией базы: `catalog mcp -db cat.db`. Конфигурация для Claude Desktop и совместимых клиентов:\n\n")
	w("```json\n{\n  \"mcpServers\": {\n    \"bas-catalog\": { \"command\": \"catalog\", \"args\": [\"mcp\", \"-db\", \"cat.db\"] }\n  }\n}\n```\n\n")
	w("| Инструмент | Аргументы | Что делает |\n|---|---|---|\n")
	w("| `search_components` | `query`, `category`, `brand`, `limit`, `full` | поиск, как `/api/search` |\n")
	w("| `get_component` | `slug` | карточка с источниками, как `/api/component/{slug}` |\n")
	w("| `check_compatibility` | `components[]`, `motors` | проверка по 8 правилам |\n")
	w("| `recommend_build` | `auw_kg`, `cells`, `motors`, `thrust_ratio`, `protocol`, `connector`, `top` | подбор комплекта |\n")
	w("| `list_manufacturers` | `query`, `segment`, `country`, `drone_only`, `limit`, `offset` | справочник сайтов: производители, магазины, поставщики |\n")
	w("| `catalog_stats` | — | объём реестра и таксономия |\n\n")

	w("## Ограничения\n\n")
	w("- Реестр не продаёт и не хранит цены и наличие — только технические характеристики со ссылкой на производителя.\n")
	w("- Значения берутся со страниц производителей и магазинов как есть; ошибки на исходной странице переходят в реестр, поэтому у каждого значения есть ссылка.\n")
	w("- Ошибки возвращаются как HTTP-статус и текст; несуществующий `slug` — 404.\n")
	return b.String()
}

func codeList(ks []string) string {
	if len(ks) == 0 {
		return "—"
	}
	out := make([]string, len(ks))
	for i, k := range ks {
		out[i] = "`" + k + "`"
	}
	return strings.Join(out, ", ")
}

// apiMD serves the markdown: /api.md downloads it, /api.md?view=1 and /llms.txt
// show it inline as plain text.
func (s *Server) apiMD(w http.ResponseWriter, r *http.Request) {
	md := s.apiMarkdown(baseURL(r))
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-cache")
	if r.URL.Path == "/llms.txt" || r.URL.Query().Get("view") == "1" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="bas-catalog-api.md"`)
	}
	w.Write([]byte(md))
}

// ruCount formats n with thin-space thousands and the Russian noun form:
// ruCount(16743, "компонент", "компонента", "компонентов") = "16 743 компонента".
// For "от N производителей" the genitive forms are passed instead.
func ruCount(n int, one, few, many string) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + " " + s[i:]
	}
	form := many
	if n%100 < 11 || n%100 > 14 {
		switch n % 10 {
		case 1:
			form = one
		case 2, 3, 4:
			form = few
		}
	}
	return s + " " + form
}
