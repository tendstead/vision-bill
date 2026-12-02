package benchmark

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/tendstead/vision-bill/internal/domain"
)

func TestComparabilityUsesFrozenReceiptAndPhotoIdentity(t *testing.T) {
	photos := []inputImage{{Path: "front.png", SHA256: "front"}, {Path: "back.png", SHA256: "back"}}
	newInputs := func() []manifestInput {
		return []manifestInput{
			{ReceiptID: "first", Expected: json.RawMessage(base), Images: append([]inputImage(nil), photos...)},
			{ReceiptID: "second", Expected: json.RawMessage(replace(base, `"Shop"`, `"Other Shop"`))},
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*compareInput)
		want   []string
	}{
		{"other receipt with identical content", func(in *compareInput) { in.manifest.Inputs[0].ReceiptID = "replacement" }, []string{"dataset_changed"}},
		{"expected values exchanged between receipts", func(in *compareInput) {
			a, b := &in.manifest.Inputs[0], &in.manifest.Inputs[1]
			a.Expected, b.Expected = b.Expected, a.Expected
		}, []string{"dataset_changed"}},
		{"different photo contents", func(in *compareInput) { in.manifest.Inputs[0].Images[0].SHA256 = "new" }, []string{"dataset_changed"}},
		{"different photo order", func(in *compareInput) {
			images := in.manifest.Inputs[0].Images
			images[0], images[1] = images[1], images[0]
		}, []string{"dataset_changed"}},
		{"receipt order, photo paths and confidence are incidental", func(in *compareInput) {
			in.manifest.Inputs[0].Images[0].Path = "relocated.png"
			in.manifest.Inputs[0].Expected = json.RawMessage(replace(base, `"confidence": 80`, `"confidence": 90`))
			in.manifest.Inputs[0], in.manifest.Inputs[1] = in.manifest.Inputs[1], in.manifest.Inputs[0]
			in.run.DatasetFingerprint = "another persisted fingerprint"
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := testCompareRun("baseline", "model", "digest", "endpoint")
			first.manifest.Inputs = newInputs()
			second := testCompareRun("second", "model", "digest", "endpoint")
			second.manifest.Inputs = newInputs()
			tc.change(second)
			verdict := testComparability(first, second)
			assertReasonCodes(t, verdict, tc.want)
		})
	}
}

func TestComparabilityChecksSharedModelAcrossSelectedRuns(t *testing.T) {
	first := testCompareRun("first", "baseline-model", "unrelated-digest", "endpoint")
	second := testCompareRun("second", "shared-model", "digest-1", "endpoint")
	third := testCompareRun("third", "shared-model", "digest-2", "endpoint")
	verdict := testComparability(first, second, third)
	assertReasonCodes(t, verdict, []string{"model_digest_changed"})
	reason := verdict.Reasons[0]
	if reason.ModelID == nil || *reason.ModelID != "shared-model" || !reflect.DeepEqual(reason.RunIDs, []string{"third"}) {
		t.Fatalf("unexpected mismatch: %+v", reason)
	}
}

func TestComparabilityReportsUnknownDigestAcrossEndpoints(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		firstDigest, secondDigest     string
		firstEndpoint, secondEndpoint string
		want                          []string
	}{
		{"matching digests across endpoints", "digest", "digest", "endpoint-a", "endpoint-b", nil},
		{"no digests at the same endpoint", "", "", "endpoint-a", "endpoint-a", nil},
		{"neither digest known across endpoints", "", "", "endpoint-a", "endpoint-b", []string{"model_digest_unverified"}},
		{"one digest known across endpoints", "digest", "", "endpoint-a", "endpoint-b", []string{"model_digest_unverified"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := testCompareRun("first", "model", tc.firstDigest, tc.firstEndpoint)
			second := testCompareRun("second", "model", tc.secondDigest, tc.secondEndpoint)
			assertReasonCodes(t, testComparability(first, second), tc.want)
		})
	}
}

func TestComparabilityAllowsNumbersOnlyVariant(t *testing.T) {
	first := testCompareRun("first", "model", "digest", "endpoint")
	first.manifest.PromptHashes = map[string]string{"1": "standard-prompt"}
	first.manifest.ValidationSchemaSHA = "standard-schema"
	second := testCompareRun("second", "model", "digest", "endpoint")
	second.manifest.PromptHashes = map[string]string{"1": "different-prompt"}
	second.manifest.ValidationSchemaSHA = "different-schema"
	assertReasonCodes(t, testComparability(first, second), []string{"prompt_changed", "schema_changed"})

	if err := json.Unmarshal([]byte(`{"numbers_only":true}`), &second.manifest.Options); err != nil {
		t.Fatal(err)
	}
	verdict := testComparability(first, second)
	assertReasonCodes(t, verdict, []string{"prompt_variant_changed"})
	if !nonBlocking[verdict.Reasons[0].Code] {
		t.Fatalf("focused variant must remain selectable: %+v", verdict.Reasons[0])
	}
}

func testCompareRun(id, model, digest, endpoint string) *compareInput {
	var digestPtr *string
	if digest != "" {
		digestPtr = &digest
	}
	return &compareInput{
		run:      domain.BenchmarkRun{ID: id, ModelIDs: []string{model}, Status: "completed", DatasetFingerprint: "expected contents only"},
		manifest: &manifest{EndpointFingerprint: &endpoint},
		digests:  map[string]*string{model: digestPtr},
	}
}

func testComparability(first *compareInput, others ...*compareInput) Comparability {
	return (&Service{}).comparability(append([]*compareInput{first}, others...), func(in *compareInput) *compareInput {
		if in != first {
			return first
		}
		return nil
	})
}

func assertReasonCodes(t *testing.T, verdict Comparability, want []string) {
	t.Helper()
	var got []string
	for _, reason := range verdict.Reasons {
		got = append(got, reason.Code)
	}
	if !reflect.DeepEqual(got, want) || verdict.Comparable != (len(want) == 0) {
		t.Fatalf("got comparable=%t, reasons=%v; want reasons=%v", verdict.Comparable, got, want)
	}
}
