package httpadapter

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	portin "github.com/guifami/pix-payments-api/internal/application/ports/in"
	"github.com/guifami/pix-payments-api/internal/application/usecase"
	"github.com/guifami/pix-payments-api/internal/domain/account"
	"github.com/guifami/pix-payments-api/internal/testsupport"

	"github.com/gin-gonic/gin"
)

func init() { gin.SetMode(gin.TestMode) }

type ping struct{ err error }

func (p ping) PingContext(context.Context) error { return p.err }

type api struct {
	t        *testing.T
	store    *testsupport.Store
	payments portin.PaymentUseCase
	handler  http.Handler
}

func newAPI(t *testing.T, cfg RouterConfig, db Pinger) *api {
	t.Helper()
	store := testsupport.NewStore()
	accounts, keys := store.AccountRepository(), store.KeyRepository()
	payments := usecase.NewPaymentService(store, store.PaymentRepository(), accounts, keys, store)
	router, err := NewRouter(cfg, usecase.NewAccountService(store, accounts), usecase.NewPixKeyService(store, keys, accounts), payments, db)
	if err != nil {
		t.Fatal(err)
	}
	return &api{t: t, store: store, payments: payments, handler: router}
}

func (a *api) call(method, path, body string, headers ...string) (*httptest.ResponseRecorder, map[string]any) {
	a.t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		request.Header.Set(headers[i], headers[i+1])
	}
	response := httptest.NewRecorder()
	a.handler.ServeHTTP(response, request)
	var content map[string]any
	_ = json.Unmarshal(response.Body.Bytes(), &content)
	return response, content
}

func (a *api) expect(status int, method, path, body string, headers ...string) map[string]any {
	a.t.Helper()
	response, content := a.call(method, path, body, headers...)
	if response.Code != status {
		a.t.Fatalf("%s %s = %d %s, want %d", method, path, response.Code, response.Body, status)
	}
	return content
}

func (a *api) newAccount(name, cpf string) string {
	a.t.Helper()
	return a.expect(http.StatusCreated, "POST", "/api/v1/accounts", `{"owner_name":"`+name+`","cpf":"`+cpf+`"}`)["id"].(string)
}

func TestPaymentThroughTheAPI(t *testing.T) {
	a := newAPI(t, RouterConfig{}, ping{})
	ana, maria := a.newAccount("Ana", "11144477735"), a.newAccount("Maria", "52998224725")
	a.expect(200, "POST", "/api/v1/accounts/"+ana+"/deposit", `{"amount_cents":50000}`)
	a.expect(201, "POST", "/api/v1/pix/keys", `{"account_id":"`+maria+`","key_type":"EMAIL","key_value":"maria@example.com"}`)
	a.expect(200, "GET", "/api/v1/pix/keys/maria@example.com", "")

	payment := a.expect(202, "POST", "/api/v1/pix/payments", `{"payer_account_id":"`+ana+`","receiver_key":"maria@example.com","amount_cents":15000}`)
	if payment["status"] != "PENDING" {
		t.Errorf("payment = %v", payment)
	}
	id := payment["id"].(string)
	if err := a.payments.Process(context.Background(), id); err != nil {
		t.Fatal(err)
	}

	payment = a.expect(200, "GET", "/api/v1/pix/payments/"+id, "")
	if payment["status"] != "COMPLETED" || payment["receiver_account_id"] != maria || payment["completed_at"] == nil {
		t.Errorf("payment = %v", payment)
	}
	if balance := a.expect(200, "GET", "/api/v1/accounts/"+maria+"/balance", ""); balance["balance_cents"] != 15000.0 || balance["balance"] != "R$ 150.00" {
		t.Errorf("balance = %v", balance)
	}
	if acc := a.expect(200, "GET", "/api/v1/accounts/"+ana, ""); acc["balance_cents"] != 35000.0 {
		t.Errorf("account = %v", acc)
	}
	for _, path := range []string{"/accounts/" + ana + "/pix/payments", "/accounts/" + maria + "/pix/keys"} {
		if response, _ := a.call("GET", "/api/v1"+path, ""); response.Code != 200 || !strings.HasPrefix(response.Body.String(), `[{"id"`) {
			t.Errorf("%s = %d %s", path, response.Code, response.Body)
		}
	}
	a.expect(204, "DELETE", "/api/v1/pix/keys/maria@example.com?account_id="+maria, "")
}

func TestErrors(t *testing.T) {
	a := newAPI(t, RouterConfig{}, ping{})
	ana := a.newAccount("Ana", "11144477735")
	a.expect(201, "POST", "/api/v1/pix/keys", `{"account_id":"`+ana+`","key_type":"CPF","key_value":"11144477735"}`)
	nobody := "00000000-0000-0000-0000-000000000000"
	pay := func(payer, key string) string {
		return `{"payer_account_id":"` + payer + `","receiver_key":"` + key + `","amount_cents":100}`
	}

	for _, test := range []struct {
		status             int
		method, path, body string
	}{
		{400, "POST", "/accounts", `{}`},
		{400, "POST", "/accounts", `{"owner_name":"Ana","cpf":"11111111111"}`},
		{409, "POST", "/accounts", `{"owner_name":"Ana","cpf":"11144477735"}`},
		{400, "GET", "/accounts/123", ``},
		{404, "GET", "/accounts/" + nobody, ``},
		{404, "GET", "/accounts/" + nobody + "/balance", ``},
		{400, "POST", "/accounts/" + ana + "/deposit", `{"amount_cents":-5}`},
		{404, "POST", "/accounts/" + nobody + "/deposit", `{"amount_cents":5}`},
		{400, "POST", "/pix/keys", `{"account_id":"123"}`},
		{400, "POST", "/pix/keys", `{"account_id":"` + ana + `","key_type":"CARD","key_value":"1"}`},
		{409, "POST", "/pix/keys", `{"account_id":"` + ana + `","key_type":"CPF","key_value":"11144477735"}`},
		{404, "GET", "/pix/keys/nothing", ``},
		{400, "DELETE", "/pix/keys/11144477735", ``},
		{403, "DELETE", "/pix/keys/11144477735?account_id=" + nobody, ``},
		{400, "POST", "/pix/payments", `not json`},
		{400, "POST", "/pix/payments", pay(ana, "11144477735")},
		{404, "POST", "/pix/payments", pay(ana, "nothing")},
		{404, "GET", "/pix/payments/" + nobody, ``},
	} {
		if content := a.expect(test.status, test.method, "/api/v1"+test.path, test.body); content["message"] == "" {
			t.Errorf("%s %s has no message", test.method, test.path)
		}
	}
}

func TestUnexpectedErrorsAreHidden(t *testing.T) {
	a := newAPI(t, RouterConfig{}, ping{})
	ana := a.newAccount("Ana", "11144477735")
	a.store.Fail["keys.FindByAccountID"] = errors.New("secret detail")
	a.store.Fail["payments.FindByPayerAccountID"] = context.DeadlineExceeded

	if content := a.expect(500, "GET", "/api/v1/accounts/"+ana+"/pix/keys", ""); content["message"] != "internal server error" {
		t.Errorf("content = %v", content)
	}
	a.expect(504, "GET", "/api/v1/accounts/"+ana+"/pix/payments", "")
}

func TestHealthAndDocumentation(t *testing.T) {
	newAPI(t, RouterConfig{}, ping{}).expect(200, "GET", "/health", "")
	newAPI(t, RouterConfig{}, ping{errors.New("down")}).expect(503, "GET", "/health", "")

	response, _ := newAPI(t, RouterConfig{}, ping{}).call("GET", "/swagger/index.html", "")
	if response.Code != 200 || !strings.Contains(response.Header().Get("Content-Security-Policy"), "script-src 'self'") {
		t.Errorf("swagger = %d %v", response.Code, response.Header())
	}
}

func TestAPIKey(t *testing.T) {
	a := newAPI(t, RouterConfig{APIKeys: []string{"one", "two"}}, ping{})
	path := "/api/v1/pix/keys/nothing"
	a.expect(401, "GET", path, "")
	a.expect(401, "GET", path, "", "X-API-Key", "three")
	a.expect(404, "GET", path, "", "X-API-Key", "two")
	a.expect(200, "GET", "/health", "")
}

func TestCORS(t *testing.T) {
	a := newAPI(t, RouterConfig{AllowedOrigins: []string{"https://shop.example"}}, ping{})
	for origin, want := range map[string]string{"https://shop.example": "https://shop.example", "https://other.example": ""} {
		response, _ := a.call("OPTIONS", "/api/v1/accounts", "", "Origin", origin)
		if got := response.Header().Get("Access-Control-Allow-Origin"); response.Code != 204 || got != want {
			t.Errorf("%s = %d %q, want %q", origin, response.Code, got, want)
		}
	}
	a.expect(200, "GET", "/health", "", "Origin", "https://shop.example")
}

func TestRateLimit(t *testing.T) {
	a := newAPI(t, RouterConfig{RateLimitRPS: 1}, ping{})
	a.expect(200, "GET", "/health", "")
	a.expect(200, "GET", "/health", "")
	a.expect(429, "GET", "/health", "", "X-Forwarded-For", "9.9.9.9")

	now := time.Now()
	limiter := NewRateLimiter(1)
	limiter.now = func() time.Time { return now }
	limiter.allow("1.1.1.1")
	now = now.Add(time.Hour)
	if limiter.allow("2.2.2.2"); len(limiter.clients) != 1 {
		t.Errorf("%d clients remembered, want 1", len(limiter.clients))
	}
}

func TestIdempotency(t *testing.T) {
	a := newAPI(t, RouterConfig{}, ping{})
	ana := a.newAccount("Ana", "11144477735")
	deposit := func() (*httptest.ResponseRecorder, map[string]any) {
		return a.call("POST", "/api/v1/accounts/"+ana+"/deposit", `{"amount_cents":100}`, "X-Idempotency-Key", "abc")
	}

	first, _ := deposit()
	second, _ := deposit()
	if first.Body.String() != second.Body.String() || second.Header().Get(replayedHeader) != "true" {
		t.Errorf("first = %s, second = %s", first.Body, second.Body)
	}
	if balance := a.store.Accounts[ana].Balance; balance != 100 {
		t.Errorf("balance = %d, want 100", balance)
	}
}

func TestIdempotencyStore(t *testing.T) {
	now := time.Now()
	store := NewIdempotencyStore(24 * time.Hour)
	store.now = func() time.Time { return now }

	if _, taken := store.begin("key"); taken {
		t.Fatal("a new key was taken")
	}
	if previous, taken := store.begin("key"); !taken || previous.done {
		t.Error("a running request must hold its key")
	}
	store.finish("key", 500, nil)
	if _, taken := store.begin("key"); taken {
		t.Error("a failed request must free its key")
	}
	store.finish("key", 201, []byte("{}"))
	now = now.Add(25 * time.Hour)
	if _, taken := store.begin("key"); taken {
		t.Error("an old key must expire")
	}
}

type slowAccounts struct {
	portin.AccountUseCase
	started, release chan struct{}
}

func (s slowAccounts) Deposit(context.Context, string, int64) (*account.Account, error) {
	close(s.started)
	<-s.release
	panic("the handler broke")
}

func TestRepeatedRequestWhileTheFirstRuns(t *testing.T) {
	slow := slowAccounts{started: make(chan struct{}), release: make(chan struct{})}
	router, err := NewRouter(RouterConfig{}, slow, nil, nil, ping{})
	if err != nil {
		t.Fatal(err)
	}
	a := &api{t: t, handler: router}
	path := "/api/v1/accounts/00000000-0000-0000-0000-000000000000/deposit"

	finished := make(chan int)
	go func() {
		response, _ := a.call("POST", path, `{"amount_cents":100}`, "X-Idempotency-Key", "abc")
		finished <- response.Code
	}()
	<-slow.started
	a.expect(409, "POST", path, `{"amount_cents":100}`, "X-Idempotency-Key", "abc")
	close(slow.release)
	if status := <-finished; status != 500 {
		t.Errorf("status after the panic = %d, want 500", status)
	}
}
