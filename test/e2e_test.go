// Package test runs the built plugins in released pdbq and pdbr images,
// against a real database.
//
// It needs Docker and the output of cmd/build (make test-e2e). PDBQ_IMAGE,
// PDBR_IMAGE and POSTGRES_IMAGE choose other images.
package test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const schema = `
CREATE SCHEMA shop;
CREATE TABLE shop.person (id int PRIMARY KEY, full_name text NOT NULL);
CREATE TABLE shop.order_line (id int PRIMARY KEY, person_id int NOT NULL REFERENCES shop.person, unit_price int NOT NULL);
CREATE INDEX ON shop.order_line (person_id);
CREATE TABLE shop.clash (id int PRIMARY KEY, a_b int, "aB" int);
INSERT INTO shop.person VALUES (1, 'Ada');
INSERT INTO shop.order_line VALUES (7, 1, 30);
INSERT INTO shop.clash VALUES (9, 1, 2);
CREATE FUNCTION shop.total_price() RETURNS bigint STABLE LANGUAGE sql AS 'SELECT sum(unit_price) FROM shop.order_line';
CREATE FUNCTION shop.person_order_count(p shop.person) RETURNS bigint STABLE LANGUAGE sql AS 'SELECT count(*) FROM shop.order_line WHERE person_id = p.id';
`

const database = "postgres://postgres:postgres@db:5432/postgres"

func image(product string) string {
	if v := os.Getenv(strings.ToUpper(product) + "_IMAGE"); v != "" {
		return v
	}
	return map[string]string{
		"pdbq":     "ghcr.io/suprbdev/pdbq:1.10.0",
		"pdbr":     "ghcr.io/suprbdev/pdbr:1.8.0",
		"postgres": "postgres:18-alpine",
	}[product]
}

func docker(args ...string) (string, error) {
	var out, errOut bytes.Buffer
	cmd := exec.Command("docker", args...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("docker %s: %w\n%s", strings.Join(args, " "), err, errOut.String())
	}
	return strings.TrimSpace(out.String()), nil
}

func mustDocker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := docker(args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

var network string

func TestMain(m *testing.M) {
	if _, err := os.Stat("../dist/checksums.txt"); err != nil {
		fmt.Println("skipping: no built plugins, run make test-e2e")
		os.Exit(0)
	}
	code, err := withDatabase(m.Run)
	if err != nil {
		fmt.Println(err)
		code = 1
	}
	os.Exit(code)
}

func withDatabase(run func() int) (code int, err error) {
	network = fmt.Sprintf("pdb-plugins-%d", os.Getpid())
	if _, err := docker("network", "create", network); err != nil {
		return 0, err
	}
	defer func() { _, _ = docker("network", "rm", network) }()
	db, err := docker("run", "-d", "--rm", "--network", network, "--network-alias", "db", "-e", "POSTGRES_PASSWORD=postgres", image("postgres"))
	if err != nil {
		return 0, err
	}
	defer func() { _, _ = docker("rm", "-f", "-v", db) }()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(300 * time.Millisecond) {
		if _, err = docker("exec", db, "psql", "-h", "127.0.0.1", "-U", "postgres", "-v", "ON_ERROR_STOP=1", "-c", "SELECT 1"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			return 0, err
		}
	}
	if _, err := docker("exec", db, "psql", "-h", "127.0.0.1", "-U", "postgres", "-v", "ON_ERROR_STOP=1", "-c", schema); err != nil {
		return 0, err
	}
	return run(), nil
}

// load is a plugin to load, and its settings as a YAML flow mapping.
type load struct{ plugin, settings string }

// container creates a container of product that loads plugins and runs args.
func container(t *testing.T, product string, plugins []load, args ...string) string {
	t.Helper()
	sums, err := os.ReadFile("../dist/checksums.txt")
	if err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf(`database: {url: %q}
schema: {schemas: [shop]}
auth: {mode: headers, headers: {trusted_proxies: ["0.0.0.0/0"]}}
roles: {switch: false}
plugins:
  load:
`, database)
	dir := t.TempDir()
	for _, l := range plugins {
		var hash string
		for _, line := range strings.Split(string(sums), "\n") {
			if h, ok := strings.CutSuffix(line, "  "+l.plugin+"/plugin.yaml"); ok {
				hash = h
			}
		}
		config += fmt.Sprintf("    - {path: /plugins/%s, sha256: %q, allow: [names, request], settings: %s}\n", l.plugin, hash, l.settings)
		if err := os.CopyFS(filepath.Join(dir, "plugins", l.plugin), os.DirFS("../dist/"+l.plugin)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	id := mustDocker(t, append([]string{"create", "--network", network, "-p", "127.0.0.1::8080", image(product)}, args...)...)
	t.Cleanup(func() { _, _ = docker("rm", "-f", id) })
	mustDocker(t, "cp", dir+"/plugins", id+":/plugins")
	mustDocker(t, "cp", dir+"/config.yaml", id+":/config.yaml")
	return id
}

// serve starts product with one plugin and returns its URL.
func serve(t *testing.T, product, plugin, settings string) string {
	t.Helper()
	return serveAll(t, product, load{plugin, settings})
}

// serveAll starts product with plugins and returns its URL.
func serveAll(t *testing.T, product string, plugins ...load) string {
	t.Helper()
	id := container(t, product, plugins, "serve", "--config", "/config.yaml")
	mustDocker(t, "start", id)
	url := "http://" + mustDocker(t, "port", id, "8080/tcp")
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if res, err := http.Get(url + "/readyz"); err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return url
			}
		}
		if time.Now().After(deadline) {
			logs, _ := exec.Command("docker", "logs", id).CombinedOutput()
			t.Fatalf("%s did not start:\n%s", product, logs)
		}
	}
}

// request sends an HTTP request with claims, given as header names after the
// product's claim prefix, and returns the status and the body without spaces
// between tokens.
func request(t *testing.T, product, method, url, body string, claims map[string]string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	prefix := map[string]string{"pdbq": "X-Pdbq-Claim-", "pdbr": "X-Pdbr-Claim-"}[product]
	for k, v := range claims {
		req.Header.Set(prefix+k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if json.Compact(&out, raw) != nil {
		return res.StatusCode, string(raw)
	}
	return res.StatusCode, out.String()
}

func graphql(t *testing.T, url, query string, claims map[string]string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		t.Fatal(err)
	}
	_, got := request(t, "pdbq", http.MethodPost, url+"/graphql", string(body), claims)
	return got
}

var (
	user   = map[string]string{"Sub": "u1"}
	tenant = map[string]string{"Sub": "u1", "Tenant": "7"}
)

func TestRequestPolicyOnPdbq(t *testing.T) {
	t.Parallel()
	url := serve(t, "pdbq", "request_policy", `{required_claims: [tenant], allow: ["query:*", "mutation:create*"], deny: ["query:allClashes", "query:__*"]}`)
	for _, tc := range []struct {
		name, query string
		claims      map[string]string
		want        string
	}{
		{"allowed", `{ allPeople(condition: {id: 1}) { nodes { fullName } } }`, tenant, `{"data":{"allPeople":{"nodes":[{"fullName":"Ada"}]}}}`},
		{"missing claim", `{ allPeople { nodes { id } } }`, user, `"message":"the claim tenant is required","extensions":{"code":"operation_rejected","reason":"missing_claim"}`},
		{"denied", `{ allClashes { nodes { id } } }`, tenant, `"message":"query allClashes is not allowed","extensions":{"code":"operation_rejected","reason":"not_allowed"}`},
		{"denied under an alias", `{ allPeople { nodes { id } } x: allClashes { nodes { id } } }`, tenant, `"reason":"not_allowed"`},
		{"denied in a fragment", `query { ...F } fragment F on Query { allClashes { nodes { id } } }`, tenant, `"reason":"not_allowed"`},
		{"introspection denied", `{ __schema { queryType { name } } }`, tenant, `"message":"query __schema is not allowed"`},
		{"__typename", `{ __typename }`, tenant, `{"data":{"__typename":"Query"}}`},
		{"not in allow", `mutation { deletePersonById(input: {id: 1}) { clientMutationId } }`, tenant, `"message":"mutation deletePersonById is not allowed"`},
		{"mutation in allow", `mutation { createClash(input: {clash: {id: 1}}) { clientMutationId } }`, tenant, `{"data":{"createClash":{"clientMutationId":null}}}`},
	} {
		if got := graphql(t, url, tc.query, tc.claims); !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}

	// The README says that nested fields are not checked.
	for _, query := range []string{
		`mutation { createClash(input: {clash: {id: 2}}) { query { allClashes { nodes { id } } } } }`,
		`mutation { createPerson(input: {person: {id: 2, fullName: "Bo"}}) { query { allClashes { totalCount } } } }`,
	} {
		if got := graphql(t, url, query, tenant); !strings.Contains(got, `"allClashes":{`) || strings.Contains(got, "errors") {
			t.Errorf("a nested field is refused now, update the README: %s", got)
		}
	}
}

func TestRequestPolicyOnPdbr(t *testing.T) {
	t.Parallel()
	url := serve(t, "pdbr", "request_policy", `{required_claims: [tenant], allow: ["GET:*", "POST:rpc/total_price"], deny: ["GET:clash"]}`)
	for _, tc := range []struct {
		name, method, path string
		claims             map[string]string
		status             int
		want               string
	}{
		{"allowed", "GET", "/person?select=full_name&id=eq.1", tenant, 200, `[{"full_name":"Ada"}]`},
		{"HEAD", "HEAD", "/person", tenant, 200, ""},
		{"HEAD denied as GET", "HEAD", "/clash", tenant, 403, ""},
		{"missing claim", "GET", "/person", user, 403, `"detail":"the claim tenant is required"`},
		{"denied", "GET", "/clash", tenant, 403, `"detail":"GET clash is not allowed"`},
		{"not in allow", "DELETE", "/person/1", tenant, 403, `"code":"operation_rejected","reason":"not_allowed"`},
		{"function in allow", "POST", "/rpc/total_price", tenant, 200, "30"},
	} {
		if status, got := request(t, "pdbr", tc.method, url+tc.path, "", tc.claims); status != tc.status || !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %d %s, want %d %s", tc.name, status, got, tc.status, tc.want)
		}
	}

	// The README says that embedded resources are not checked.
	url = serve(t, "pdbr", "request_policy", `{deny: ["*:order_line"]}`)
	if status, _ := request(t, "pdbr", "GET", url+"/order_line", "", user); status != 403 {
		t.Errorf("denied resource: %d", status)
	}
	if status, got := request(t, "pdbr", "GET", url+"/person?select=order_line(unit_price)&id=eq.1", "", user); status != 200 || !strings.Contains(got, `"unit_price":30`) {
		t.Errorf("an embedded resource is refused now, update the README: %d %s", status, got)
	}
}

func TestNameCaseOnPdbr(t *testing.T) {
	t.Parallel()
	url := serve(t, "pdbr", "name_case", `{fields: camel, paths: kebab}`)
	for _, tc := range []struct {
		name, path string
		status     int
		want       string
	}{
		{"columns", "/order-line", 200, `[{"id":7,"personId":1,"unitPrice":30}]`},
		{"select, filter and order", "/order-line?select=unitPrice&personId=eq.1&order=id.desc", 200, `[{"unitPrice":30}]`},
		{"embedded relation", "/person?select=fullName,orderLine(unitPrice)&id=eq.1", 200, `[{"fullName":"Ada","orderLine":[{"unitPrice":30}]}]`},
		{"computed column", "/person?select=orderCount&id=eq.1", 200, `[{"orderCount":"1"}]`},
		{"function", "/rpc/total-price", 200, "30"},
		{"old path", "/order_line", 404, ""},
		{"old name", "/order-line?select=unit_price", 400, ""},
		{"first of two columns with one name", "/clash?id=eq.9", 200, `[{"id":9,"aB":1}]`},
	} {
		if status, got := request(t, "pdbr", "GET", url+tc.path, "", user); status != tc.status || !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %d %s, want %d %s", tc.name, status, got, tc.status, tc.want)
		}
	}
	if status, got := request(t, "pdbr", "POST", url+"/person", `{"id": 5, "fullName": "Cy"}`, user); status != 201 || !strings.Contains(got, `"fullName":"Cy"`) {
		t.Errorf("request body: %d %s", status, got)
	}
	if _, got := request(t, "pdbr", "GET", url+"/openapi.json", "", user); !strings.Contains(got, `"/order-line"`) || !strings.Contains(got, `"unitPrice"`) || strings.Contains(got, `"unit_price"`) {
		t.Error("the OpenAPI document does not have the new names")
	}
}

func TestNameCaseOnPdbq(t *testing.T) {
	t.Parallel()
	url := serve(t, "pdbq", "name_case", `{fields: snake}`)
	for _, tc := range []struct{ name, query, want string }{
		{"columns", `{ allOrderLines { nodes { id person_id unit_price } } }`, `[{"id":7,"person_id":1,"unit_price":30}]`},
		{"relations", `{ allPeople(condition: {id: 1}) { nodes { full_name order_count order_lines_by_person_id { nodes { person_by_person_id { full_name } } } } } }`,
			`[{"full_name":"Ada","order_count":"1","order_lines_by_person_id":{"nodes":[{"person_by_person_id":{"full_name":"Ada"}}]}}]`},
		{"filter", `{ allOrderLines(filter: {person_id: {equalTo: 1}}) { totalCount } }`, `{"totalCount":1}`},
		{"orderBy values as before", `{ allOrderLines(orderBy: [PERSON_ID_DESC]) { nodes { id } } }`, `[{"id":7}]`},
	} {
		if got := graphql(t, url, tc.query, user); !strings.Contains(got, tc.want) {
			t.Errorf("%s: got %s, want %s", tc.name, got, tc.want)
		}
	}
}

// TestRulesAfterRenames: the README says that the rules of request_policy match
// the paths that name_case makes.
func TestRulesAfterRenames(t *testing.T) {
	t.Parallel()
	kebab := load{"name_case", `{paths: kebab}`}
	for _, tc := range []struct {
		deny   string
		status int
	}{{"GET:order_line", 200}, {"GET:order-line", 403}} {
		url := serveAll(t, "pdbr", load{"request_policy", `{deny: ["` + tc.deny + `"]}`}, kebab)
		if status, got := request(t, "pdbr", "GET", url+"/order-line", "", user); status != tc.status {
			t.Errorf("deny %s: got %d %s, want %d", tc.deny, status, got, tc.status)
		}
	}
}

// TestRefusedSettings: a mistake in the settings stops the server from
// starting, and says what is wrong.
func TestRefusedSettings(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ product, plugin, settings, want string }{
		{"pdbq", "request_policy", `{}`, "set required_claims, allow or deny"},
		{"pdbr", "request_policy", `{deny: ["delete:person"]}`, `deny: "delete:person": the type is not * or one of`},
		{"pdbr", "name_case", `{fields: kebab}`, `fields: "kebab" is not camel, snake or keep`},
	} {
		id := container(t, tc.product, []load{{tc.plugin, tc.settings}}, "serve", "--config", "/config.yaml")
		out, err := exec.Command("docker", "start", "-a", id).CombinedOutput()
		if err == nil || !strings.Contains(string(out), tc.want) {
			t.Errorf("%s with %s %s: %v\n%s", tc.product, tc.plugin, tc.settings, err, out)
		}
	}
}
