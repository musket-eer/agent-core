package llm

import "testing"

func TestReviewRequiresAllDimensions(t *testing.T) {
	report := reviewReport{}
	for _, key := range []string{"grounding", "progression", "clarity", "alignment"} {
		if report.valid() {
			t.Fatal("partial report accepted")
		}
		report[key] = reviewFinding{"unknown", "No supporting evidence"}
	}
	if !report.valid() {
		t.Fatal("complete report rejected")
	}
	report["grounding"] = reviewFinding{"pass", ""}
	if report.valid() {
		t.Fatal("missing explanation accepted")
	}
	report["grounding"] = reviewFinding{"likely", "unclear"}
	if report.valid() {
		t.Fatal("invalid verdict accepted")
	}
}
