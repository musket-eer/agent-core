package chatgpt

import (
	"agent-core/internal/mcp"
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
				return base + op[:len(op)-2] + `2","title":"Physics","description":"Intro","units":[{"title":"Orbital motion","objective":"Explain gravity","assessment":"Describe gravity.","ref":"` + res.Ref + `","quote":"` + q + `"}]}`
			}
			run(t, db, "create_course_from_document", create("invented"), "invalid_evidence")
			run(t, db, "create_course_from_url", create("Gravity"), "invalid_evidence")
			json.Unmarshal([]byte(run(t, db, "create_course_from_document", create("Gravity"), "course_id")), &res)
			course := base + `,"course_id":"` + res.ID + `"`
			run(t, db, "list_course_sources", course+"}", "Notes")
			run(t, db, "search_course_content", course+`,"query":"gravity"}`, "gravity")
			if school == "agent" {
				run(t, db, "search_course_content", course+`,"query":"ORBITAL"}`, "step")
				run(t, db, "search_course_content", course+`,"query":"describe"}`, "assessment")
				var count int
				if err := db.QueryRow("select count(*) from agent_school.versions where course_id=$1 and jsonb_array_length(snapshot->'steps')=1 and jsonb_array_length(snapshot->'rubric')=1", res.ID).Scan(&count); err != nil || count != 1 {
					t.Fatalf("draft missing: %v", err)
				}
			}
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
			urlCourse := run(t, db, "create_course_from_url", strings.Replace(create("Gravity"), "000000000002", "000000000004", 1), "course_id")
			if err := json.Unmarshal([]byte(urlCourse), &res); err != nil || res.ID == "" {
				t.Fatal("missing URL course")
			}
			webCourse := base + `,"course_id":"` + res.ID + `"`
			var links struct{ Items []struct{ Ref string } }
			if json.Unmarshal([]byte(run(t, db, "list_course_sources", webCourse+"}", "example.org/physics")), &links) != nil || len(links.Items) != 1 {
				t.Fatal("missing page")
			}
			run(t, db, "get_source_citations", webCourse+`,"ref":"`+links.Items[0].Ref+`"}`, "Web page")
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

func TestSourceIsolation(t *testing.T) {
	db := fixture(t)
	if _, err := db.Exec("insert into agent_school.members(user_id,tenant) values ('" + actor + "',gen_random_uuid()) on conflict do nothing"); err != nil {
		t.Fatal(err)
	}
	grant(t, db, "{read,write,materials,instructor_sources}")
	for i, school := range []string{"human", "agent"} {
		opposite := []string{"agent", "human"}[i]
		args := fmt.Sprintf(`{"school":"%s","name":"Only %s","text":"A private passage","operation_id":"20000000-0000-4000-800%d-000000000001"}`, school, school, i)
		var entry struct{ Ref string }
		if json.Unmarshal([]byte(run(t, db, "attach_learning_source", args, "ref")), &entry) != nil || entry.Ref == "" {
			t.Fatal("missing source")
		}
		lookup := func(sc string) string { return fmt.Sprintf(`{"school":"%s","ref":"%s"}`, sc, entry.Ref) }
		run(t, db, "get_source_citations", lookup(opposite), "not_found")
		run(t, db, "get_source_citations", lookup(school), "A private passage")
		run(t, db, "create_course_from_document", fmt.Sprintf(`{"school":"%s","operation_id":"30000000-0000-4000-800%d-000000000001","title":"Example","description":"Example","units":[{"title":"Test","objective":"Test","assessment":"Test","ref":"%s","quote":"private"}]}`, opposite, i, entry.Ref), "not_found")
		grant(t, db, []string{"{read,write,instructor_sources}", "{read,write,materials}"}[i])
		run(t, db, "get_source_citations", lookup(school), "forbidden")
		run(t, db, "attach_learning_source", args, "forbidden")
		grant(t, db, "{read,write,materials,instructor_sources}")
		if _, err := db.Exec("update agent_school.course_evidence set owner_id=$1 where ref=$2", other, entry.Ref); err != nil {
			t.Fatal(err)
		}
		run(t, db, "get_source_citations", lookup(school), "not_found")
	}
}

func TestSourceOriginal(t *testing.T) {
	db := fixture(t)
	grant(t, db, "{read,write,materials,instructor_sources}")
	if _, err := db.Exec("insert into agent_school.members(user_id,tenant) values ('" + actor + "',gen_random_uuid()) on conflict do nothing"); err != nil {
		t.Fatal(err)
	}
	for i, school := range []string{"human", "agent"} {
		rpc := func(payload string) string {
			var result string
			if err := db.QueryRow("select public.course_evidence($1,$2::jsonb)", school, payload).Scan(&result); err != nil {
				t.Fatal(err)
			}
			return result
		}
		var upload struct {
			SHA256 string
			Refs   []string
		}
		if json.Unmarshal([]byte(rpc(`{"upload":"YWJj"}`)), &upload) != nil || upload.SHA256 != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
			t.Fatal("wrong original digest")
		}
		saved := rpc(fmt.Sprintf(`{"entries":[{"name":"scan.png","location":"Image · OCR","role":"reference","text":"Read this sentence","quote":"Read this","file_sha256":"%s"}]}`, upload.SHA256))
		if json.Unmarshal([]byte(saved), &upload) != nil || len(upload.Refs) != 1 {
			t.Fatal(saved)
		}
		args := fmt.Sprintf(`{"school":"%s","operation_id":"50000000-0000-4000-800%d-000000000001","title":"Scan","description":"Example","units":[{"title":"Test","objective":"Test","assessment":"Test","ref":"%s","quote":"sentence"}]}`, school, i, upload.Refs[0])
		var course struct {
			ID string `json:"course_id"`
		}
		if json.Unmarshal([]byte(run(t, db, "create_course_from_document", args, "course_id")), &course) != nil {
			t.Fatal("course")
		}
		base := fmt.Sprintf(`{"school":"%s","course_id":"%s"`, school, course.ID)
		var links struct{ Items []struct{ Ref string } }
		if json.Unmarshal([]byte(run(t, db, "list_course_sources", base+"}", "scan.png")), &links) != nil || len(links.Items) != 1 {
			t.Fatal("link")
		}
		ref := links.Items[0].Ref
		var cite struct {
			OCR   bool   `json:"ocr_label"`
			Start int    `json:"start_char"`
			File  string `json:"file_sha256"`
		}
		raw := run(t, db, "get_source_citations", base+`,"ref":"`+ref+`"}`, "Image · OCR")
		if json.Unmarshal([]byte(raw), &cite) != nil || !cite.OCR || cite.Start != 10 || cite.File != upload.SHA256 || strings.Contains(raw, "YWJj") {
			t.Fatal(raw)
		}
		if !strings.Contains(rpc(`{"download":"`+ref+`"}`), "YWJj") {
			t.Fatal("original unavailable")
		}
	}
}

func TestURLToolContract(t *testing.T) {
	calls := 0
	tools := catalogue(func(_ context.Context, subject, action string, raw json.RawMessage) (json.RawMessage, error) {
		if subject != actor || action != "source_preflight" {
			t.Fatalf("unexpected call %s", action)
		}
		calls++
		return json.RawMessage(`{"ref":"already-imported"}`), nil
	})
	for _, tool := range tools {
		if tool.Name != "attach_learning_source" {
			continue
		}
		for i, school := range []string{"human", "agent"} {
			base := fmt.Sprintf(`{"school":"%s","url":"https://example.com/","operation_id":"90000000-0000-4000-800%d-000000000001"`, school, i)
			for _, field := range []string{"name", "location", "text", "ref"} {
				_, err := tool.Call(context.Background(), mcp.Learner{ID: actor}, json.RawMessage(base+`,"`+field+`":"unwanted"}`))
				if err == nil || !strings.Contains(err.Error(), "Omit name") {
					t.Fatalf("%s: %v", field, err)
				}
			}
			if _, err := tool.Call(context.Background(), mcp.Learner{ID: actor}, json.RawMessage(base+"}")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if calls != 2 {
		t.Fatalf("expected two preflights, got %d", calls)
	}
}
