package benchmark

import (
	"encoding/json"

	"github.com/tendstead/vision-bill/internal/domain"
	"github.com/tendstead/vision-bill/internal/llm"
)

// Field states. The first two count as correct.
const (
	fieldCorrect    = "correct"
	fieldEquivalent = "equivalent" // the same value, written differently
	fieldWrong      = "wrong"
	fieldMissing    = "missing" // the row was not extracted
	fieldExtra      = "extra"   // the row is not on the verified receipt
)

// FieldResult is the outcome of one compared value. Counted is false when the
// scoring options ignore the field.
type FieldResult struct {
	Path     string `json:"path"`
	Field    string `json:"field"`
	Expected any    `json:"expected"`
	Actual   any    `json:"actual"`
	Status   string `json:"status"`
	Counted  bool   `json:"counted"`
}

func fieldStatus(exact, equal bool) string {
	switch {
	case !equal:
		return fieldWrong
	case exact:
		return fieldCorrect
	}
	return fieldEquivalent
}

// unpairedRow lists the values of a missing or extra row.
func unpairedRow(group, path, status string, row any, scoring ScoringOptions) []FieldResult {
	values, _ := jsonValue(row).(map[string]any)
	var out []FieldResult
	for _, field := range groupFields[group] {
		name := field[len(group)+1:]
		value, ok := values[name]
		if !ok {
			continue
		}
		f := FieldResult{Path: path + "." + name, Field: field, Status: status, Counted: scoring.checks(field)}
		if status == fieldMissing {
			f.Expected = value
		} else {
			f.Actual = value
		}
		out = append(out, f)
	}
	return out
}

// rescore compares the stored values of a result again without running the
// model. It reports false when the result has no usable stored values.
func rescore(expected, actual []byte, options ExperimentOptions) (Detail, bool) {
	if len(expected) == 0 || len(actual) == 0 {
		return Detail{}, false
	}
	if options.NumbersOnly {
		var e, a *llm.FocusedReceipt
		if json.Unmarshal(expected, &e) != nil || json.Unmarshal(actual, &a) != nil || e == nil || a == nil {
			return Detail{}, false
		}
		return focusedScore(e, a, options.Scoring), true
	}
	e, expectedIssues := domain.ParseReceipt(expected, domain.Options{})
	a, actualIssues := domain.ParseReceipt(actual, domain.Options{})
	if expectedIssues != nil || actualIssues != nil {
		return Detail{}, false
	}
	return DetailedScore(e, a, options.IncludeClassification, options.Scoring), true
}

// rescoreResult adds the outcome of every field to a stored result. With
// replace, the scores and differences follow the options as well.
func rescoreResult(item map[string]any, options ExperimentOptions, replace bool) {
	if item["success"] != true {
		return
	}
	var detail Detail
	ok := false
	if item["expected"] != nil && item["actual"] != nil {
		expected, _ := json.Marshal(item["expected"])
		actual, _ := json.Marshal(item["actual"])
		detail, ok = rescore(expected, actual, options)
	}
	if ok {
		item["fields"] = detail.Fields
	}
	if !replace {
		return
	}
	if !ok {
		delete(item, "scores")
		delete(item, "differences")
		return
	}
	item["version"], item["scores"], item["differences"], item["rows"] = detail.Version, detail.Scores, detail.Differences, detail.Rows
}

// rescoreCells replaces the stored scores of a run and its averages.
func (in *compareInput) rescoreCells() {
	type total struct {
		sum   float64
		count int
	}
	totals := map[string]total{}
	for key, c := range in.cells {
		if !c.Success {
			continue
		}
		c.Scores = nil
		var snapshots [2]json.RawMessage
		if in.manifest != nil && json.Unmarshal(c.Snapshots, &snapshots) == nil {
			if detail, ok := rescore(snapshots[0], snapshots[1], in.manifest.Options); ok {
				c.Scores = detail.Scores
			}
		}
		if score, ok := c.Scores["normalized"].(float64); ok {
			t := totals[c.ModelID]
			totals[c.ModelID] = total{t.sum + score, t.count + 1}
		}
		in.cells[key] = c
	}
	for i := range in.sums {
		in.sums[i].AverageScore = nil
		if t := totals[in.sums[i].ModelID]; t.count > 0 {
			average := t.sum / float64(t.count)
			in.sums[i].AverageScore = &average
		}
	}
}
