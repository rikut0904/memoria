package billing

import (
	"github.com/labstack/echo/v4"
	"github.com/stripe/stripe-go/v82"
	"github.com/stripe/stripe-go/v82/webhook"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStatus(t *testing.T) {
	now := time.Unix(1000, 0)
	for _, tc := range []struct {
		state string
		end   int64
		plan  string
	}{
		{"", 0, "free"}, {"active", 1001, "premium"}, {"active", 1000, "free"}, {"trialing", 1002, "premium"}, {"canceled", 2000, "free"}, {"past_due", 2000, "free"}, {"incomplete", 2000, "free"},
	} {
		s := subscription{Status: tc.state, CurrentPeriodEnd: time.Unix(tc.end, 0), CancelAtPeriodEnd: true}
		if got := s.status(now); got.Plan != tc.plan || tc.state != "" && !got.Cancel {
			t.Errorf("%+v got %+v", tc, got)
		}
	}
}
func TestProjection(t *testing.T) {
	s := &stripe.Subscription{ID: "sub_1", Customer: &stripe.Customer{ID: "cus_1"}, Status: "active", Items: &stripe.SubscriptionItemList{Data: []*stripe.SubscriptionItem{{Price: &stripe.Price{ID: "price_1"}, CurrentPeriodEnd: 1234}}}}
	row, err := project(s, "sub_1", "cus_1", "price_1")
	if err != nil || row == nil || row.CurrentPeriodEnd.Unix() != 1234 {
		t.Fatal(row, err)
	}
	if _, err := project(s, "sub_1", "cus_2", "price_1"); err == nil {
		t.Fatal("accepted wrong customer")
	}
	if row, err := project(s, "sub_1", "cus_1", "price_2"); row != nil || err != nil {
		t.Fatal(row, err)
	}
}
func TestSignature(t *testing.T) {
	h := Handler{Secret: "whsec_test", Price: "price_test", Retrieve: stripe.NewClient("sk_test_example").V1Subscriptions.Retrieve}
	body := `{"object":"event","api_version":"` + stripe.APIVersion + `","type":"invoice.paid","data":{"object":{}}}`
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: []byte(body), Secret: h.Secret})
	for payload, want := range map[string]int{body: 204, body + " ": 400} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(payload))
		r.Header.Set("Stripe-Signature", signed.Header)
		w := httptest.NewRecorder()
		if err := h.Webhook(echo.New().NewContext(r, w)); err != nil || w.Code != want {
			t.Fatal(err, w.Code, want)
		}
	}
}
