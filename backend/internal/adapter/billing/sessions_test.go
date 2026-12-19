package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stripe/stripe-go/v82"
)

func TestCheckout(t *testing.T) {
	for _, tc := range []struct {
		name, open, subs, want string
		conflict               bool
	}{
		{"new", "", "", "https://checkout.stripe.com/new", false},
		{"resume", `{"mode":"subscription","metadata":{"memoria_price":"price_test"},"url":"https://checkout.stripe.com/open"}`, "", "https://checkout.stripe.com/open", false},
		{"active", "", `{"status":"active"}`, "", true},
		{"payment failed", "", `{"status":"past_due"}`, "", true},
		{"restart", "", `{"status":"canceled"}`, "https://checkout.stripe.com/new", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.FormValue("customer") != "cus_test" {
					t.Error("customer missing")
				}
				switch r.Method + " " + r.URL.Path {
				case "GET /v1/checkout/sessions":
					fmt.Fprintf(w, `{"object":"list","data":[%s]}`, tc.open)
				case "GET /v1/subscriptions":
					fmt.Fprintf(w, `{"object":"list","data":[%s]}`, tc.subs)
				case "POST /v1/checkout/sessions":
					for k, v := range map[string]string{"mode": "subscription", "line_items[0][price]": "price_test", "line_items[0][quantity]": "1", "success_url": "https://example.com/settings?checkout=success", "cancel_url": "https://example.com/settings"} {
						if r.FormValue(k) != v {
							t.Errorf("wrong %s", k)
						}
					}
					fmt.Fprint(w, `{"url":"https://checkout.stripe.com/new"}`)
				default:
					t.Error(r.URL.Path)
					w.WriteHeader(400)
				}
			}))
			defer server.Close()
			client := stripe.NewClient("sk_test_example", stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{URL: stripe.String(server.URL)})))
			h := Handler{Client: client, Price: "price_test"}
			url, err := h.checkout(context.Background(), "cus_test", "https://example.com/settings")
			if url != tc.want || errors.Is(err, errSubscribed) != tc.conflict || (!tc.conflict && err != nil) {
				t.Fatal(url, err)
			}
		})
	}
}
