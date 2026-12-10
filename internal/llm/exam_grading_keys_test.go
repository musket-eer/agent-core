package llm

import "testing"

func TestExamAcceptsRubricAndModelAnswersWithoutKeywordKeys(t *testing.T) {
	raw := `TITLE: Example
QUESTION_START
ID: q_1
TYPE: short_text
PROMPT: Why is the equation still balanced?
POINTS: 2
RUBRIC: The same change is made to both sides
QUESTION_END
QUESTION_START
ID: q_2
TYPE: long_text
PROMPT: Explain how to solve x + 3 = 8.
POINTS: 2
MODEL_ANSWER: Subtract three from both sides.
QUESTION_END
QUESTION_START
ID: q_3
TYPE: short_text
PROMPT: Explain what equality means.
POINTS: 2
ANSWER_KEY:
QUESTION_END`
	artifact, violations, err := parseExamOutput(raw, GenerateExamContractRequest{QuestionCount: 3}, "exam_test")
	if err != nil || len(violations) != 1 || violations[0] != "questions[2] missing grading keys" {
		t.Fatalf("unexpected validation: %v (%v)", violations, err)
	}
	for _, id := range []string{"q_1", "q_2"} {
		key := artifact.GradingBundle.QuestionBy[id]
		if missingRequiredGradingKey(key) || !shouldUseLLMGrading(key, true) {
			t.Fatalf("%s should be gradable", id)
		}
	}
}
