package chatgpt

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agent-core/internal/llm"
	"agent-core/internal/mcp"
	"github.com/golang-jwt/jwt/v5"
)

func TestSignedOAuthThroughDatabase(t *testing.T) {
	db := fixture(t)
	const issuer = "https://learning.example/auth/v1"
	const resource = "https://api.example/mcp/oauth"
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	jwks, _ := json.Marshal(map[string]any{"keys": []map[string]string{{"kid": "test", "kty": "EC", "alg": "ES256", "crv": "P-256", "x": encode(key.X.FillBytes(make([]byte, 32))), "y": encode(key.Y.FillBytes(make([]byte, 32)))}}})
	auth, err := llm.NewMCPOAuthAuthenticator(issuer, string(jwks), resource, client)
	if err != nil {
		t.Fatal(err)
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{"iss": issuer, "sub": actor, "aud": resource, "exp": time.Now().Add(time.Minute).Unix(), "role": "authenticated", "mcp_scope": "mcp:connect", "client_id": client})
	tok.Header["kid"] = "test"
	bearer, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	tools := catalogue(database(db, client))
	if len(HumanOnly(tools)) != 12 {
		t.Fatal("unexpected human catalog")
	}
	h, err := mcp.NewOAuthHandler(auth, resource, issuer, tools)
	if err != nil {
		t.Fatal(err)
	}
	post := func(method, params string) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/mcp/oauth", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"`+method+`","params":`+params+`}`))
		r.Header.Set("Authorization", "Bearer "+bearer)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || strings.Contains(w.Body.String(), bearer) || strings.Contains(w.Body.String(), other) {
			t.Fatal("unexpected response", w.Code)
		}
		return w.Body.String()
	}
	if !strings.Contains(post("initialize", `{"protocolVersion":"2025-11-25"}`), "protocolVersion") {
		t.Fatal("initialize")
	}
	list := post("tools/list", "{}")
	if strings.Count(list, `"readOnlyHint"`) != 20 || strings.Count(list, `"securitySchemes"`) != 40 {
		t.Fatal("catalog annotations")
	}
	const read = `{"name":"list_courses","arguments":{}}`
	if _, err = db.Exec("set local role mostlearned_mcp"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(post("tools/call", read), "isError") {
		t.Fatal("read before consent")
	}
	db.Exec("reset role")
	grant(t, db, "{read}")
	db.Exec("set local role mostlearned_mcp")
	if !strings.Contains(post("tools/call", read), actor) {
		t.Fatal("own course missing")
	}
	result := post("tools/call", `{"name":"generate_lesson","arguments":{"lesson_id":"`+actor+`","explanation":"A quadratic","example":"Square x","visual":{"kind":"function_plot","title":"Square","params":{"a":1,"b":0,"c":0,"xMin":-4,"xMax":4}}}}`)
	var out struct {
		Result struct{ Content []struct{ Type, Data string } }
	}
	if json.Unmarshal([]byte(result), &out) != nil || len(out.Result.Content) != 2 || out.Result.Content[1].Type != "image" {
		t.Fatal("preview missing")
	}
	data, err := base64.StdEncoding.DecodeString(out.Result.Content[1].Data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	db.Exec("reset role")
	grant(t, db, "{}")
	db.Exec("set local role mostlearned_mcp")
	if !strings.Contains(post("tools/call", read), "isError") {
		t.Fatal("stale permission")
	}
}
