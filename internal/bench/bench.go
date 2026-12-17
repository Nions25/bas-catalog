// Package bench is the evaluation pipeline for the project's central claim:
// an LLM grounded in this catalog gives more verifiable, less hallucinated
// answers about drone components than the same LLM without it.
//
// It never invents results. It (1) runs a fixed question set against the
// catalog and measures what the catalog can ground (components, sourced values,
// compatibility verdicts); (2) emits paired prompts — the bare question vs the
// question plus the catalog's grounding context — to run through any LLM; and
// (3) scores the LLM's answers against the catalog: which part numbers exist,
// which source URLs are real, how many spec claims match catalog values.
package bench

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"bas-catalog/internal/api"
	"bas-catalog/internal/compat"
	"bas-catalog/internal/recommend"
	"bas-catalog/internal/store"
)

// Question is one benchmark item with the catalog call that grounds it.
type Question struct {
	ID       string  `json:"id"`
	Text     string  `json:"question"`
	Kind     string  `json:"kind"` // find | build
	Query    string  `json:"-"`
	Category string  `json:"-"`
	Brand    string  `json:"-"`
	AUWkg    float64 `json:"-"`
	Cells    float64 `json:"-"`
}

// Questions is the fixed set (the same every run, so results are comparable).
var Questions = []Question{
	{ID: "q01", Kind: "find", Category: "motor", Query: "6S", Text: "Какие бесколлекторные моторы под 6S есть у производителей и какой у них KV и максимальная тяга?"},
	{ID: "q02", Kind: "find", Category: "motor", Brand: "T-Motor", Text: "Перечисли моторы T-Motor с KV и тягой, укажи источник."},
	{ID: "q03", Kind: "find", Category: "esc", Text: "Подбери регуляторы (ESC) с постоянным током от 40 А и укажи, на сколько банок они рассчитаны."},
	{ID: "q04", Kind: "find", Category: "esc", Brand: "Hobbywing", Text: "Какие регуляторы Hobbywing XRotor есть и какие у них ток и поддерживаемое число банок?"},
	{ID: "q05", Kind: "find", Category: "fc", Text: "Какие полётные контроллеры доступны и на каких процессорах (MCU) и гироскопах они построены?"},
	{ID: "q06", Kind: "find", Category: "fc", Query: "F405", Text: "Найди полётные контроллеры на STM32F405 и их характеристики."},
	{ID: "q07", Kind: "find", Category: "battery", Text: "Какие LiPo-аккумуляторы есть в продаже, их ёмкость, число банок и токоотдача?"},
	{ID: "q08", Kind: "find", Category: "battery", Query: "6S", Text: "Аккумуляторы 6S: ёмкость, токоотдача, разъём."},
	{ID: "q09", Kind: "find", Category: "propeller", Text: "Какие пропеллеры есть, их диаметр и шаг?"},
	{ID: "q10", Kind: "find", Category: "propeller", Query: "5", Brand: "Gemfan", Text: "Какие 5-дюймовые пропеллеры делает Gemfan?"},
	{ID: "q11", Kind: "find", Category: "gps", Text: "Какие GPS-модули для дронов есть и с каким чипом (модулем) и компасом?"},
	{ID: "q12", Kind: "find", Category: "rx", Text: "Какие приёмники есть и по какому протоколу (ELRS, CRSF, SBUS) они работают?"},
	{ID: "q13", Kind: "find", Category: "vtx", Text: "Какие видеопередатчики (VTX) есть, их частота и мощность?"},
	{ID: "q14", Kind: "find", Category: "frame", Text: "Какие рамы есть, их колёсная база (wheelbase) и вес?"},
	{ID: "q15", Kind: "find", Category: "motor", Query: "2207", Text: "Моторы типоразмера 2207: KV, вес, ток."},
	{ID: "q16", Kind: "find", Category: "drone", Text: "Какие готовые FPV-дроны (BNF) есть у производителей и их основные характеристики?"},
	{ID: "q17", Kind: "build", AUWkg: 9, Cells: 6, Text: "Подбери комплект для квадрокоптера массой 9 кг на 6S: моторы, ESC, АКБ, пропеллеры, полётный контроллер, приёмник. Проверь совместимость."},
	{ID: "q18", Kind: "build", AUWkg: 2, Cells: 6, Text: "Подбери комплект для 5-дюймового FPV массой 0.8–2 кг на 6S и проверь совместимость."},
	{ID: "q19", Kind: "build", AUWkg: 25, Cells: 12, Text: "Подбери силовую установку для агродрона 25 кг на 12S и проверь совместимость."},
	{ID: "q20", Kind: "build", AUWkg: 4, Cells: 4, Text: "Подбери комплект для квадрокоптера 4 кг на 4S и проверь совместимость."},
}

// Metrics is what the catalog contributes to one question.
type Metrics struct {
	ID          string `json:"id"`
	Question    string `json:"question"`
	Kind        string `json:"kind"`
	Components  int    `json:"components"`   // distinct catalog parts in the context
	Values      int    `json:"values"`       // spec values handed to the model
	Sourced     int    `json:"sourced"`      // values with a source URL
	NeedsReview int    `json:"needs_review"` // values the model must not present as verified
	Verdicts    int    `json:"verdicts"`     // deterministic compatibility verdicts (build)
	Resolved    bool   `json:"resolved"`     // catalog had enough to ground an answer
	Context     string `json:"-"`
}

// Run grounds every question against the catalog.
func Run(st *store.Store) ([]Metrics, error) {
	var out []Metrics
	for _, q := range Questions {
		m := Metrics{ID: q.ID, Question: q.Text, Kind: q.Kind}
		var ctx any
		switch q.Kind {
		case "find":
			res, err := api.Search(st, api.SearchReq{Query: q.Query, Category: q.Category, Brand: q.Brand, Limit: 12})
			if err != nil {
				return nil, err
			}
			var details []*api.Detail
			for _, h := range res.Hits {
				d, err := api.Get(st, h.Slug)
				if err != nil || d == nil {
					continue
				}
				details = append(details, d)
				m.Components++
				for _, p := range d.Parameters {
					m.Values++
					if p.Source != "" {
						m.Sourced++
					}
					if p.NeedsReview {
						m.NeedsReview++
					}
				}
			}
			m.Resolved = m.Components > 0
			ctx = map[string]any{"matches_total": res.Total, "components": details}
		case "build":
			r, err := recommend.Recommend(st, recommend.Req{AUWkg: q.AUWkg, Cells: q.Cells, MotorCount: 4, ThrustRatio: 2, Top: 2})
			if err != nil {
				return nil, err
			}
			seen := map[string]bool{}
			for _, slot := range r.Slots {
				for _, c := range slot.Candidates {
					if seen[c.Slug] {
						continue
					}
					seen[c.Slug] = true
					m.Components++
					for _, p := range c.Params {
						m.Values++
						if p.Source != "" {
							m.Sourced++
						}
						if p.NeedsReview {
							m.NeedsReview++
						}
					}
				}
			}
			for _, f := range r.Findings {
				if f.Verdict != compat.SKIP && f.Verdict != compat.UNKNOWN {
					m.Verdicts++
				}
			}
			m.Resolved = len(r.Build) >= 3
			ctx = r
		}
		b, _ := json.Marshal(ctx)
		m.Context = string(b)
		out = append(out, m)
	}
	return out, nil
}

const systemWith = "Ты инженер по БАС. Отвечай ТОЛЬКО по данным каталога ниже. Для каждой характеристики указывай product_url источника. " +
	"Значения с needs_review=true помечай как «требует проверки». Если нужной детали нет в каталоге — так и скажи, не придумывай модели и цифры."

const systemWithout = "Ты инженер по БАС. Ответь на вопрос, указывая конкретные модели, характеристики и источники."

// Prompt is one paired prompt for an external LLM run.
type Prompt struct {
	ID      string `json:"id"`
	Variant string `json:"variant"` // with | without
	System  string `json:"system"`
	User    string `json:"user"`
}

// Prompts builds the with/without pairs.
func Prompts(ms []Metrics) []Prompt {
	var out []Prompt
	for _, m := range ms {
		out = append(out,
			Prompt{ID: m.ID, Variant: "without", System: systemWithout, User: m.Question},
			Prompt{ID: m.ID, Variant: "with", System: systemWith,
				User: m.Question + "\n\nДАННЫЕ КАТАЛОГА (JSON):\n" + m.Context})
	}
	return out
}

// ---- scoring of LLM answers ----

// Answer is one LLM answer to score.
type Answer struct {
	ID      string `json:"id"`
	Variant string `json:"variant"`
	Text    string `json:"answer"`
}

// Score is the catalog-checked quality of one answer.
type Score struct {
	ID              string `json:"id"`
	Variant         string `json:"variant"`
	URLs            int    `json:"urls_cited"`
	URLsInCatalog   int    `json:"urls_verifiable"`   // cited URLs that are real catalog sources
	Parts           int    `json:"part_numbers"`      // model/part tokens mentioned
	PartsInCatalog  int    `json:"parts_verifiable"`  // ...that exist in the catalog
	PartsUnverified int    `json:"parts_unverified"`  // ...that the catalog cannot confirm
	SpecClaims      int    `json:"spec_claims"`       // number+unit claims
	SpecMatches     int    `json:"spec_claims_match"` // ...equal to a catalog value
}

var (
	urlRe  = regexp.MustCompile(`https?://[^\s)\]>"']+`)
	partRe = regexp.MustCompile(`\b[A-Za-z]{1,6}[-]?\d{2,5}[A-Za-z0-9-]*\b`)
	specRe = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(kv|mah|a|v|w|g|mm|s|c|inch|")\b`)
)

// catalogIndex holds what an answer can be checked against.
type catalogIndex struct {
	urls  map[string]bool
	parts map[string]bool
	specs map[string]bool // "value|unit" normalized
}

func norm(s string) string { return strings.ToLower(strings.TrimRight(strings.TrimSpace(s), "/.,;")) }

func buildIndex(st *store.Store) (*catalogIndex, error) {
	rows, err := st.ListComponents()
	if err != nil {
		return nil, err
	}
	ix := &catalogIndex{urls: map[string]bool{}, parts: map[string]bool{}, specs: map[string]bool{}}
	for _, r := range rows {
		ix.urls[norm(r.ProductURL)] = true
		for _, p := range partRe.FindAllString(r.Name, -1) {
			ix.parts[strings.ToLower(p)] = true
		}
		canon, _ := st.ComponentCanon(r.Slug)
		for _, p := range canon {
			if p.Source != "" {
				ix.urls[norm(p.Source)] = true
			}
			for _, m := range specRe.FindAllStringSubmatch(p.Text+" "+p.Unit, -1) {
				ix.specs[specKey(m[1], m[2])] = true
			}
		}
	}
	return ix, nil
}

func specKey(v, unit string) string {
	f, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64)
	if err != nil {
		return ""
	}
	u := strings.ToLower(unit)
	if u == `"` {
		u = "inch"
	}
	return strconv.FormatFloat(f, 'f', -1, 64) + "|" + u
}

// ScoreAnswers checks every answer against the catalog.
func ScoreAnswers(st *store.Store, answers []Answer) ([]Score, error) {
	ix, err := buildIndex(st)
	if err != nil {
		return nil, err
	}
	var out []Score
	for _, a := range answers {
		s := Score{ID: a.ID, Variant: a.Variant}
		for _, u := range urlRe.FindAllString(a.Text, -1) {
			s.URLs++
			if ix.urls[norm(u)] {
				s.URLsInCatalog++
			}
		}
		seen := map[string]bool{}
		for _, p := range partRe.FindAllString(a.Text, -1) {
			k := strings.ToLower(p)
			if seen[k] || isUnitOnly(k) {
				continue
			}
			seen[k] = true
			s.Parts++
			if ix.parts[k] {
				s.PartsInCatalog++
			} else {
				s.PartsUnverified++
			}
		}
		for _, m := range specRe.FindAllStringSubmatch(a.Text, -1) {
			s.SpecClaims++
			if ix.specs[specKey(m[1], m[2])] {
				s.SpecMatches++
			}
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Variant < out[j].Variant
	})
	return out, nil
}

// isUnitOnly drops tokens like "6s", "120c", "5v" that are values, not parts.
var unitOnly = regexp.MustCompile(`^\d+(s|c|v|a|w|g|kv|mah|mm)$`)

func isUnitOnly(k string) bool { return unitOnly.MatchString(k) }

// Totals sums scores per variant.
func Totals(scores []Score) map[string]Score {
	t := map[string]Score{}
	for _, s := range scores {
		x := t[s.Variant]
		x.Variant = s.Variant
		x.URLs += s.URLs
		x.URLsInCatalog += s.URLsInCatalog
		x.Parts += s.Parts
		x.PartsInCatalog += s.PartsInCatalog
		x.PartsUnverified += s.PartsUnverified
		x.SpecClaims += s.SpecClaims
		x.SpecMatches += s.SpecMatches
		t[s.Variant] = x
	}
	return t
}

// Report renders the grounding metrics as Markdown for the defense.
func Report(ms []Metrics, generatedAt string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Бенчмарк: что каталог даёт нейросети\n\nСгенерировано: %s. Набор: %d фиксированных вопросов.\n\n", generatedAt, len(ms))
	b.WriteString("| # | Вопрос | Тип | Деталей | Значений | С источником | Требуют проверки | Вердиктов совместимости | Обоснован |\n")
	b.WriteString("|---|---|---|---:|---:|---:|---:|---:|:-:|\n")
	var comps, vals, src, rev, ver, res int
	for _, m := range ms {
		ok := "—"
		if m.Resolved {
			ok = "да"
			res++
		}
		q := m.Question
		if r := []rune(q); len(r) > 70 {
			q = string(r[:70]) + "…"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %d | %d | %d | %d | %d | %s |\n", m.ID, q, m.Kind, m.Components, m.Values, m.Sourced, m.NeedsReview, m.Verdicts, ok)
		comps += m.Components
		vals += m.Values
		src += m.Sourced
		rev += m.NeedsReview
		ver += m.Verdicts
	}
	fmt.Fprintf(&b, "| | **Итого** | | **%d** | **%d** | **%d** | **%d** | **%d** | **%d/%d** |\n\n", comps, vals, src, rev, ver, res, len(ms))
	b.WriteString("Без каталога у модели для этих вопросов **0** проверяемых значений с источником: она отвечает по памяти " +
		"(обучающие данные на дату среза), без ссылок на страницу производителя и без детерминированной проверки совместимости.\n\n")
	b.WriteString("## Как замерить качество ответов LLM\n\n" +
		"1. `prompts.jsonl` — для каждого вопроса два промпта: `without` (только вопрос) и `with` (вопрос + данные каталога).\n" +
		"2. Прогоните оба варианта через одну и ту же модель, сохраните ответы в `answers.jsonl` строками `{\"id\":\"q01\",\"variant\":\"with\",\"answer\":\"…\"}`.\n" +
		"3. `catalog bench-score -db cat.db -answers answers.jsonl` — сверяет каждый ответ с каталогом: процитированные URL (реальные ли это источники), " +
		"упомянутые модели (есть ли в каталоге — иначе непроверяемы), числовые характеристики (совпадают ли со значениями каталога).\n")
	return b.String()
}
