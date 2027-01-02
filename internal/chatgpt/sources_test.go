package chatgpt

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestSources(t *testing.T) {
	for i, school := range []string{"human", "agent"} {
		t.Run(school, func(t *testing.T) {
			db := fixture(t)
			base := `{"school":"` + school + `"`
			run(t, db, "list_course_sources", base+"}", "forbidden")
			grant(t, db, "{read,write,materials,instructor_sources}")
			if i == 1 {
				if _, err := db.Exec("insert into agent_school.members(user_id,tenant) values ('" + actor + "',gen_random_uuid()) on conflict do nothing"); err != nil {
					t.Fatal(err)
				}
			}
			op := fmt.Sprintf(`,"operation_id":"40000000-0000-4000-800%d-000000000001"`, i)
			args := base + op + `,"name":"Notes","text":"Gravity attracts bodies."}`
			var res struct {
				Ref string
				ID  string `json:"course_id"`
			}
			json.Unmarshal([]byte(run(t, db, "attach_learning_source", args, "ref")), &res)
			run(t, db, "attach_learning_source", args, res.Ref)
			run(t, db, "get_source_citations", base+`,"ref":"`+res.Ref+`"}`, "Gravity")
			create := func(q string) string {
				return base + op[:len(op)-2] + `2","title":"Physics","description":"Intro","units":[{"title":"Gravity","objective":"Explain gravity","assessment":"Describe gravity.","ref":"` + res.Ref + `","quote":"` + q + `"}]}`
			}
			run(t, db, "create_course_from_document", create("invented"), "invalid_evidence")
			run(t, db, "create_course_from_url", create("Gravity"), "invalid_evidence")
			json.Unmarshal([]byte(run(t, db, "create_course_from_document", create("Gravity"), "course_id")), &res)
			course := base + `,"course_id":"` + res.ID + `"`
			run(t, db, "list_course_sources", course+"}", "Notes")
			run(t, db, "search_course_content", course+`,"query":"gravity"}`, "gravity")
			urlArgs := base + op[:len(op)-2] + `3","url":"https://example.org/physics"}`
			var data map[string]any
			json.Unmarshal([]byte(urlArgs), &data)
			fetches := 0
			for n := 0; n < 2; n++ {
				result, err := attachSource(context.Background(), database(db, client), actor, data, json.RawMessage(urlArgs), func(context.Context, string) (string, error) { fetches++; return "Gravity attracts bodies.", nil })
				if err != nil || json.Unmarshal(result, &res) != nil || res.Ref == "" {
					t.Fatalf("url: %s %v", result, err)
				}
			}
			if fetches != 1 {
				t.Fatal("unexpected repeat fetch")
			}
			run(t, db, "create_course_from_url", strings.Replace(create("Gravity"), "000000000002", "000000000004", 1), "course_id")
			grant(t, db, "{read}")
			run(t, db, "list_course_sources", course+"}", "forbidden")
		})
	}
}
func TestSourcePreflight(t *testing.T) {
	call := func(_ context.Context, _, action string, _ json.RawMessage) (json.RawMessage, error) {
		if action != "source_preflight" {
			t.Fatal(action)
		}
		return json.RawMessage(`{"error":"forbidden"}`), nil
	}
	_, err := attachSource(context.Background(), call, actor, map[string]any{"url": "https://example.org"}, nil, func(context.Context, string) (string, error) { t.Fatal("unauthorized fetch"); return "", nil })
	if err != nil {
		t.Fatal(err)
	}
}
