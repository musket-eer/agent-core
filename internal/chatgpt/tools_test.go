package chatgpt

import (
	"agent-core/internal/mcp"
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

const client = "ca0ed833-9686-460d-96d5-6ded3896de6d"
const actor = "00000000-0000-4000-8000-000000000001"
const other = "00000000-0000-4000-8000-000000000002"

func TestRejectUnsafeConfig(t *testing.T) {
	for _, dsn := range []string{"postgres://postgres@example.com/postgres?sslmode=verify-full", "postgres://mostlearned_mcp@example.com/db?sslmode=disable"} {
		if _, _, err := Open(dsn, client); err == nil {
			t.Fatal("accepted unsafe config")
		}
	}
}
func TestOAuthTransport(t *testing.T) {
	tools := catalogue(func(_ context.Context, id, name string, args json.RawMessage) (json.RawMessage, error) {
		if id != actor || name != "list_courses" {
			t.Fatal("identity mismatch")
		}
		return json.RawMessage(`{"items":[]}`), nil
	})
	h, err := mcp.NewOAuthHandler(func(context.Context, string) (string, error) { return actor, nil }, "https://example.org/mcp/oauth", "https://auth.example.org", tools)
	if err != nil {
		t.Fatal(err)
	}
	for args, want := range map[string]string{`{}`: "items", `{"actor":"other"}`: "isError", `{"offset":-1}`: "isError"} {
		r := httptest.NewRequest("POST", "/mcp/oauth", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_courses","arguments":`+args+`}}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer opaque")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if !strings.Contains(w.Body.String(), want) {
			t.Fatal(w.Body.String())
		}
	}
}
func fixture(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("MCP_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Exec("rollback"); db.Close() })
	_, err = db.Exec(`begin;
 create table public.ml_courses_staging(id uuid primary key,owner_id uuid,creator_id uuid,title text,description text,lessons int,progress numeric,current_lesson_index int,objectives text[],difficulty_level text,weekly_hours int,fork_level int);
 create table public.ml_units_staging(id uuid primary key,course_id uuid,title text,position int,unit_objective text,unit_assessment text,current_page_index int);
 create table public.ml_tasks_staging(id uuid primary key,user_id uuid,task_title text,status text,task_deadline date,associated_course_id text,associated_project_id text,deleted_at timestamptz,completed boolean,completed_at timestamptz);
 create table public.ml_learning_reflections_staging(id uuid default gen_random_uuid(),user_id uuid,date date,user_responses jsonb,reflection_entry text,metrics jsonb);
 create table public.ml_projects_staging(id uuid primary key,user_id uuid,course_id uuid,title text,description text,status text,progress_percentage int,created_at timestamptz default now());
 create table public.ml_project_milestones(id uuid default gen_random_uuid(),project_id uuid,title text,description text,status text,order_index int,due_date date,tasks jsonb);
 insert into auth.users values('` + actor + `'),('` + other + `');
 insert into public.ml_courses_staging(id,owner_id,title) select id,id,id::text from auth.users;
 insert into public.ml_tasks_staging(id,user_id,task_title,associated_course_id) select id,id,id::text,id from auth.users;
 insert into public.ml_units_staging(id,course_id,title) select id,id,id::text from auth.users;
 set local request.jwt.claims='{"sub":"` + actor + `"}';`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}
func run(t *testing.T, db *sql.DB, action, args, want string) string {
	t.Helper()
	if _, err := db.Exec("set local role mostlearned_mcp"); err != nil {
		t.Fatal(err)
	}
	result, err := database(db, client)(context.Background(), actor, action, json.RawMessage(args))
	if err != nil || !strings.Contains(string(result), want) || strings.Contains(string(result), other) {
		t.Fatalf("%s: %s %v", action, result, err)
	}
	db.Exec("reset role")
	return string(result)
}
func grant(t *testing.T, db *sql.DB, flags string) {
	t.Helper()
	if _, err := db.Exec("select public.chatgpt_access($1::text[])", flags); err != nil {
		t.Fatal(err)
	}
}
func TestReads(t *testing.T) {
	db := fixture(t)
	run(t, db, "list_courses", "{}", "forbidden")
	grant(t, db, "{read}")
	for _, s := range []string{"list_courses", "get_learning_progress", "list_tasks", "list_course_lessons", "list_assignments", "list_evaluations"} {
		want := actor
		if s == "list_evaluations" {
			want = "items"
		}
		run(t, db, s, `{"course_id":"`+actor+`"}`, want)
		run(t, db, s, `{"course_id":"`+other+`"}`, "not_found")
	}
	grant(t, db, "{}")
	run(t, db, "list_courses", "{}", "forbidden")
}

func TestLearning(t *testing.T) {
	db := fixture(t)
	grant(t, db, "{read}")
	task := `{"task_id":"` + actor + `","operation_id":"` + actor + `","status":"done"}`
	run(t, db, "set_task_status", task, "forbidden")
	grant(t, db, "{read,write}")
	run(t, db, "set_task_status", strings.Replace(task, actor, other, 1), "not_found")
	run(t, db, "set_task_status", task, "done")
	run(t, db, "set_task_status", strings.Replace(task, "done", "todo", 1), "version_conflict")
	course := `{"operation_id":"` + other + `","title":"Algebra","description":"Intro","units":[{"title":"Slope","objective":"Find slope","assessment":"Find m"},{"title":"Area","objective":"Find area","assessment":"Find A"}]}`
	first := run(t, db, "create_course", course, "course_id")
	if first != run(t, db, "create_course", course, "course_id") {
		t.Fatal("duplicate")
	}
	var uid string
	if err := db.QueryRow("select id from public.ml_units_staging where title='Slope'").Scan(&uid); err != nil {
		t.Fatal(err)
	}
	run(t, db, "generate_lesson", `{"lesson_id":"`+uid+`"}`, "Find slope")
	result := run(t, db, "start_practice", `{"operation_id":"`+uid+`","lesson_id":"`+uid+`"}`, "choices")
	var quiz struct {
		ID      string   `json:"attempt_id"`
		Choices []string `json:"choices"`
	}
	if json.Unmarshal([]byte(result), &quiz) != nil || len(quiz.Choices) != 2 || strings.Contains(result, "correct") {
		t.Fatal(result)
	}
	choice := "1"
	if quiz.Choices[0] != "Find slope" {
		choice = "2"
	}
	run(t, db, "submit_practice", `{"choice":`+choice+`,"attempt_id":"`+quiz.ID+`","operation_id":"`+quiz.ID+`"}`, "true")
	run(t, db, "record_reflection", `{"operation_id":"00000000-0000-4000-8000-000000000003","entry":"I learned slope"}`, "saved")
}
func TestHarness(t *testing.T) {
	_, err := tutorial(json.RawMessage("{}"), map[string]any{"visual": map[string]any{"kind": "function_plot", "title": "Slope", "params": map[string]int{"a": 0, "b": 1, "c": 2, "xMin": -2, "xMax": 2}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tutorial(nil, map[string]any{"visual": map[string]string{"kind": "shell"}}); err == nil {
		t.Fatal("untrusted visual accepted")
	}
}

func TestAgentPermissions(t *testing.T) {
	db := fixture(t)
	_, err := db.Exec(`
 insert into agent_school.members values('` + actor + `',gen_random_uuid(),true);
 do $$
 declare
   c uuid; v uuid; key text;
 begin
 c:=(public.agent_school_workspace('create',null,'{"title":"SQL"}',gen_random_uuid())->>'courseId')::uuid;
 v:=(public.agent_school_workspace('draft',c,'{"baseRevision":0,"steps":["Bind parameters"],"rubric":[{"check":"Bound","mandatory":true}]}',gen_random_uuid())->>'versionId')::uuid;
 perform public.agent_school_workspace('certify',v,'{}',gen_random_uuid());
 key:=public.agent_school_management('register',null,'{"name":"chat","scope":"run"}',gen_random_uuid())->>'credential';
 perform public.chatgpt_access('{agent}',key);
 end $$;`)
	if err != nil {
		t.Fatal(err)
	}
	run(t, db, "list_courses", "{}", "forbidden")
	run(t, db, "discover_courses", "{}", "SQL")
	run(t, db, "start_assignment", "{}", "forbidden")
	grant(t, db, "{agent,run}")
	var vid string
	if err := db.QueryRow("select id from agent_school.versions limit 1").Scan(&vid); err != nil {
		t.Fatal(err)
	}
	run(t, db, "get_course_version", `{"versionId":"`+vid+`"}`, "Bind parameters")
	start := `{"versionId":"` + vid + `","operationId":"` + actor + `"}`
	result := run(t, db, "start_assignment", start, "runId")
	if result != run(t, db, "start_assignment", start, "runId") {
		t.Fatal("duplicate run")
	}
	var data map[string]string
	json.Unmarshal([]byte(result), &data)
	rid := data["runId"]
	run(t, db, "list_agent_assignments", "{}", rid)
	run(t, db, "submit_execution_evidence", `{"runId":"`+rid+`","operationId":"`+vid+`","executionId":"run-1","artifact":"fixture"}`, "runId")
	if _, err := db.Exec(`select public.agent_school_management('evaluate',$1,'{"checks":[{"passed":true,"reason":"verified"}]}',gen_random_uuid())`, rid); err != nil {
		t.Fatal(err)
	}
	run(t, db, "get_certification_status", `{"runId":"`+rid+`"}`, "certified")
	run(t, db, "get_evaluation_result", `{"runId":"`+rid+`"}`, "verified")
	run(t, db, "get_evaluation_result", `{"runId":"`+other+`"}`, "not_found")
	db.Exec("update agent_school.agents set revoked_at=now()")
	run(t, db, "discover_courses", "{}", "forbidden")
	run(t, db, "list_agent_assignments", "{}", "forbidden")
}

func TestWorkspacePermissions(t *testing.T) {
	db := fixture(t)
	_, err := db.Exec(`
 insert into public.ml_projects_staging(id,user_id,course_id,title) select id,id,id,id::text from auth.users;
 insert into public.ml_project_milestones(project_id,title,tasks) select id,id::text,'[{"title":"Checklist","completed":false,"secret":"hidden"}]'::jsonb from auth.users;
 insert into public.ml_learning_reflections_staging(user_id,date,reflection_entry,user_responses) select id,current_date,id::text,'{"private":true}'::jsonb from auth.users;`)
	if err != nil {
		t.Fatal(err)
	}
	grant(t, db, "{read,write}")
	for _, name := range []string{"list_projects", "list_reflections", "list_project_milestones"} {
		run(t, db, name, "{}", "forbidden")
	}
	grant(t, db, "{read,projects}")
	run(t, db, "list_projects", `{"course_id":"`+actor+`"}`, actor)
	run(t, db, "list_reflections", "{}", "forbidden")
	if strings.Contains(run(t, db, "list_project_milestones", `{"project_id":"`+actor+`"}`, "Checklist"), "hidden") {
		t.Fatal("unexpected checklist field")
	}
	for _, name := range []string{"list_projects", "list_project_milestones", "list_tasks"} {
		run(t, db, name, `{"project_id":"`+other+`"}`, "not_found")
	}
	grant(t, db, "{read,reflections}")
	if strings.Contains(run(t, db, "list_reflections", "{}", actor), "private") {
		t.Fatal("unexpected raw responses")
	}
	run(t, db, "list_projects", "{}", "forbidden")
	grant(t, db, "{}")
	run(t, db, "list_reflections", "{}", "forbidden")
}

func TestWorkspaceWrites(t *testing.T) {
	db := fixture(t)
	grant(t, db, "{read,write}")
	task := `{"operation_id":"` + actor + `","title":"Schedule lab","course_id":"` + actor + `","project_id":"` + actor + `","deadline":"2027-08-01T10:00:00Z"}`
	run(t, db, "create_task", task, "forbidden")
	grant(t, db, "{read,write,manage,projects}")
	const last = "10000000-0000-4000-8000-000000000005"
	if _, err := db.Exec(`insert into public.ml_projects_staging(id,user_id,course_id) select id,id,id from auth.users;
 update public.ml_units_staging set position=0;
 insert into public.ml_units_staging(id,course_id,position) values('` + last + `','` + actor + `',1);`); err != nil {
		t.Fatal(err)
	}
	run(t, db, "create_task", strings.Replace(task, `"project_id":"`+actor, `"project_id":"`+other, 1), "not_found")
	first := run(t, db, "create_task", task, "task_id")
	if first != run(t, db, "create_task", task, "task_id") {
		t.Fatal("duplicate task")
	}
	run(t, db, "list_tasks", `{"project_id":"`+actor+`"}`, "Schedule lab")
	edit := `{"operation_id":"` + other + `","course_id":"` + actor + `","title":"Changed"}`
	run(t, db, "update_course", strings.Replace(edit, actor, other, 1), "not_found")
	run(t, db, "update_course", edit, "updated")
	run(t, db, "list_courses", "{}", "Changed")
	finish := `{"operation_id":"` + last + `","lesson_id":"` + last + `"}`
	run(t, db, "complete_lesson", finish, "out_of_order")
	run(t, db, "complete_lesson", strings.ReplaceAll(finish, last, "20000000-0000-4000-8000-000000000005"), "not_found")
	run(t, db, "complete_lesson", `{"operation_id":"30000000-0000-4000-8000-000000000005","lesson_id":"`+actor+`"}`, "50")
	run(t, db, "complete_lesson", finish, "100")
	run(t, db, "get_learning_progress", "{}", "100")
}
