package billing_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"memoria/internal/adapter/billing"
	"memoria/internal/adapter/persistence"
	"memoria/internal/domain/model"

	"github.com/labstack/echo/v4"
	"github.com/stripe/stripe-go/v82"
	"github.com/stripe/stripe-go/v82/webhook"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBillingFlow(t *testing.T) {
	dsn := os.Getenv("BILLING_TEST_DSN")
	if dsn == "" {
		t.Skip("set BILLING_TEST_DSN to a PostgreSQL test database")
	}
	db, err := gorm.Open(postgres.Open(dsn))
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	tx := db.Begin()
	defer tx.Rollback()
	for _, q := range []string{"CREATE SCHEMA billing_test", "SET LOCAL search_path = billing_test"} {
		if err := tx.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := persistence.RunMigrations(tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec("INSERT INTO users (id,firebase_uid,email,role) VALUES (1,'test','user@example.org','member')").Error; err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/customers":
			fmt.Fprint(w, `{"id":"cus_1"}`)
		case "GET /v1/checkout/sessions", "GET /v1/subscriptions":
			fmt.Fprint(w, `{"object":"list","data":[]}`)
		case "POST /v1/checkout/sessions", "POST /v1/billing_portal/sessions":
			if r.FormValue("customer") != "cus_1" {
				t.Error("wrong customer")
			}
			fmt.Fprint(w, `{"url":"https://example.org/session"}`)
		case "GET /v1/subscriptions/sub_1":
			fmt.Fprintf(w, `{"id":"sub_1","customer":"cus_1","status":"active","items":{"data":[{"price":{"id":"price_1"},"current_period_end":%d}]}}`, time.Now().Add(time.Hour).Unix())
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	client := stripe.NewClient("sk_test_example", stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{URL: stripe.String(server.URL)})))
	h := billing.Handler{Client: client, DB: tx, Frontend: "https://example.org", Secret: "whsec_test", Price: "price_1", Retrieve: client.V1Subscriptions.Retrieve}
	e := echo.New()
	session := func(portal bool) {
		w := httptest.NewRecorder()
		c := e.NewContext(httptest.NewRequest("POST", "/", nil), w)
		c.Set("user", &model.User{BaseModel: model.BaseModel{ID: 1}, Email: "user@example.org"})
		if err := h.Session(portal)(c); err != nil || w.Code != 200 {
			t.Fatal(err, w.Code)
		}
	}
	session(false)
	body := `{"object":"event","api_version":"` + stripe.APIVersion + `","type":"customer.subscription.created","data":{"object":{"id":"sub_1","customer":"cus_1"}}}`
	for range 2 {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Stripe-Signature", webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: []byte(body), Secret: h.Secret}).Header)
		w := httptest.NewRecorder()
		if err := h.Webhook(e.NewContext(r, w)); err != nil || w.Code != 204 {
			t.Fatal(err, w.Code)
		}
	}
	for user, plan := range map[uint]string{1: "premium", 2: "free"} {
		w := httptest.NewRecorder()
		if err := h.Get(e.NewContext(httptest.NewRequest("GET", "/", nil), w), user); err != nil || !strings.Contains(w.Body.String(), `"plan":"`+plan+`"`) {
			t.Fatal(err, w.Body.String())
		}
	}
	session(true)
}
