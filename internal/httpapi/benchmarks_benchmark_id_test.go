package httpapi

import (
	"strings"
	"testing"
)

func TestBenchmarkIDGroupsRunsAndReruns(t *testing.T) {
	e := newEnv(t, true)
	admin, user := e.user(t, "admin", true), e.user(t, "user", false)
	e.verifiedReceiptWithPhoto(t, user, pngData)
	e.provider.set(false, modelReceipt)
	e.setDigests("sha-a")
	const base = "/api/v1/benchmarks"

	post := func(url, body string) map[string]any {
		t.Helper()
		r := e.do("POST", url, body, admin.cookie)
		if r.Code != 202 {
			t.Fatalf("%s: %d %s", url, r.Code, r.Body)
		}
		return r.json(t)
	}
	digests := func(run map[string]any, model, want string) {
		t.Helper()
		d, ok := run["model_digests"].(map[string]any)
		if !ok {
			t.Fatalf("model_digests missing or not an object: %v", run)
		}
		if d[model] != want {
			t.Fatalf("model_digests[%s] = %v, want %q (all: %v)", model, d[model], want, d)
		}
	}

	a := post(base, `{"model_ids": ["vis:1"]}`)
	if a["benchmark_id"] != a["id"] {
		t.Fatalf("plain run benchmark_id %v, want its own id %v", a["benchmark_id"], a["id"])
	}
	digests(a, "vis:1", "sha-a")

	b := post(base+"/"+a["id"].(string)+"/rerun", `{"model_ids": ["vis:2"]}`)
	if b["benchmark_id"] != a["id"] || b["parent_run_id"] != a["id"] {
		t.Fatalf("rerun: %v", b)
	}
	digests(b, "vis:2", "sha-a")

	c := post(base+"/"+b["id"].(string)+"/rerun", `{"model_ids": ["vis:1"]}`)
	if c["benchmark_id"] != a["id"] || c["parent_run_id"] != b["id"] {
		t.Fatalf("rerun of rerun: %v", c)
	}
	digests(c, "vis:1", "sha-a")

	// Status and list expose the same fields.
	st := e.do("GET", base+"/"+c["id"].(string), nil, admin.cookie).json(t)
	if st["run"].(map[string]any)["benchmark_id"] != a["id"] {
		t.Fatalf("status run: %v", st["run"])
	}
	digests(st["run"].(map[string]any), "vis:1", "sha-a")
	for _, run := range e.do("GET", base, nil, admin.cookie).json2(t) {
		if run["id"] == c["id"] && run["benchmark_id"] != a["id"] {
			t.Fatalf("list run: %v", run)
		}
	}

	// An independent run gets its own benchmark_id.
	indep := post(base, `{"model_ids": ["vis:1"]}`)
	if indep["benchmark_id"] != indep["id"] || indep["benchmark_id"] == a["id"] {
		t.Fatalf("independent run: %v", indep)
	}

	// Deleting the first run does not break the grouping.
	if r := e.do("DELETE", base+"/"+a["id"].(string), nil, admin.cookie); r.Code != 204 {
		t.Fatalf("delete first run: %d %s", r.Code, r.Body)
	}
	for _, id := range []string{b["id"].(string), c["id"].(string)} {
		run := e.do("GET", base+"/"+id, nil, admin.cookie).json(t)["run"].(map[string]any)
		if run["benchmark_id"] != a["id"] {
			t.Fatalf("run %s after deleting the first run: %v", id, run)
		}
	}

	// Sweep arms share the comparison_id as benchmark_id, and a rerun of an
	// arm joins the same benchmark.
	sw := post(base, `{"model_ids": ["vis:1"], "variants": [{"label": "one"}, {"label": "two"}]}`)
	arms := sw["runs"].([]any)
	if len(arms) != 2 {
		t.Fatalf("sweep: %v", sw)
	}
	for _, arm := range arms {
		run := arm.(map[string]any)
		if run["benchmark_id"] != sw["comparison_id"] || run["comparison_id"] != sw["comparison_id"] {
			t.Fatalf("sweep arm: %v", run)
		}
		digests(run, "vis:1", "sha-a")
	}
	armRerun := post(base+"/"+arms[0].(map[string]any)["id"].(string)+"/rerun", `{"model_ids": ["vis:2"]}`)
	if armRerun["benchmark_id"] != sw["comparison_id"] {
		t.Fatalf("rerun of sweep arm: %v", armRerun)
	}
	digests(armRerun, "vis:2", "sha-a")

	// Compare embeds the run, so it carries benchmark_id and model_digests too.
	cmp := e.do("GET", base+"/compare?runs="+b["id"].(string)+","+c["id"].(string), nil, admin.cookie)
	if cmp.Code != 200 {
		t.Fatalf("compare: %d %s", cmp.Code, cmp.Body)
	}
	for _, run := range cmp.json(t)["runs"].([]any) {
		embedded := run.(map[string]any)["run"].(map[string]any)
		if embedded["benchmark_id"] != a["id"] {
			t.Fatalf("compare run: %v", embedded)
		}
		if _, ok := embedded["model_digests"].(map[string]any); !ok {
			t.Fatalf("compare run model_digests: %v", embedded)
		}
	}
}

func TestCompareAcceptsTwentyRuns(t *testing.T) {
	e := newEnv(t, true)
	admin, user := e.user(t, "admin", true), e.user(t, "user", false)
	e.verifiedReceiptWithPhoto(t, user, pngData)
	e.provider.set(false, modelReceipt)
	const base = "/api/v1/benchmarks"
	var ids []string
	for i := 0; i < 21; i++ {
		r := e.do("POST", base, `{"model_ids": ["vis:1"]}`, admin.cookie)
		if r.Code != 202 {
			t.Fatalf("create %d: %d %s", i, r.Code, r.Body)
		}
		ids = append(ids, r.json(t)["id"].(string))
	}
	if r := e.do("GET", base+"/compare?runs="+strings.Join(ids[:11], ","), nil, admin.cookie); r.Code != 200 {
		t.Fatalf("11 runs: %d %s", r.Code, r.Body)
	}
	if r := e.do("GET", base+"/compare?runs="+strings.Join(ids[:20], ","), nil, admin.cookie); r.Code != 200 {
		t.Fatalf("20 runs: %d %s", r.Code, r.Body)
	}
	if r := e.do("GET", base+"/compare?runs="+strings.Join(ids, ","), nil, admin.cookie); r.Code != 422 ||
		!strings.Contains(r.Body.String(), "1 to 20") {
		t.Fatalf("21 runs: %d %s", r.Code, r.Body)
	}
}
