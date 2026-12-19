package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"memoria/internal/domain/model"

	"github.com/labstack/echo/v4"
	"github.com/stripe/stripe-go/v82"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errSubscribed = errors.New("subscription already exists")

func (h Handler) Session(portal bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		u, ok := c.Get("user").(*model.User)
		if !ok || u == nil || u.ID == 0 {
			return c.NoContent(http.StatusUnauthorized)
		}
		if !h.ready() {
			return c.NoContent(503)
		}
		ctx, cancel := context.WithTimeout(c.Request().Context(), 15*time.Second)
		defer cancel()
		db := h.DB.WithContext(ctx)
		if !portal {
			granted, err := hasComplimentary(db, u.ID)
			if err != nil {
				return c.NoContent(500)
			}
			if granted {
				return c.NoContent(http.StatusConflict)
			}
		}
		var owner customer
		err := db.Table("billing_customers").Where("user_id = ?", u.ID).Take(&owner).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if portal {
				return c.NoContent(404)
			}
			params := &stripe.CustomerCreateParams{Email: stripe.String(u.Email)}
			params.SetIdempotencyKey(fmt.Sprintf("memoria-customer-%d", u.ID))
			created, err := h.Client.V1Customers.Create(ctx, params)
			if err != nil || created.ID == "" {
				return c.NoContent(502)
			}
			owner = customer{UserID: u.ID, CustomerID: created.ID}
			if err := db.Table("billing_customers").Clauses(clause.OnConflict{DoNothing: true}).Create(&owner).Error; err != nil {
				return c.NoContent(500)
			}
		} else if err != nil {
			return c.NoContent(500)
		}

		settings := strings.TrimRight(h.Frontend, "/") + "/settings"
		var dest string
		if portal {
			session, err := h.Client.V1BillingPortalSessions.Create(ctx, &stripe.BillingPortalSessionCreateParams{Customer: stripe.String(owner.CustomerID), ReturnURL: stripe.String(settings)})
			if err != nil {
				return c.NoContent(502)
			}
			dest = session.URL
		} else {
			// Serialize attempts across tabs, including the first request after signup.
			err = db.Transaction(func(tx *gorm.DB) error {
				// Serialize the final entitlement check with administrative grants.
				var locked uint
				if err := tx.Raw("SELECT id FROM users WHERE id = ? FOR UPDATE", u.ID).Row().Scan(&locked); err != nil {
					return err
				}
				granted, err := hasComplimentary(tx, u.ID)
				if err != nil {
					return err
				}
				if granted {
					return errSubscribed
				}
				var current customer
				if err := tx.Table("billing_customers").Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", u.ID).Take(&current).Error; err != nil {
					return err
				}
				var e error
				dest, e = h.checkout(ctx, current.CustomerID, settings)
				return e
			})
			if errors.Is(err, errSubscribed) {
				return c.NoContent(409)
			}
			if err != nil {
				return c.NoContent(502)
			}
		}
		if dest == "" {
			return c.NoContent(502)
		}
		c.Response().Header().Set("Cache-Control", "no-store")
		return c.JSON(200, map[string]string{"url": dest})
	}
}

func (h Handler) checkout(ctx context.Context, id, settings string) (string, error) {
	customer := stripe.String(id)
	// Reuse an unfinished session before checking for completed subscriptions.
	// This also covers a checkout completed before its webhook arrives.
	for s, err := range h.Client.V1CheckoutSessions.List(ctx, &stripe.CheckoutSessionListParams{Customer: customer, Status: stripe.String("open")}) {
		if err != nil {
			return "", err
		}
		if s.Mode == "subscription" && s.Metadata["memoria_price"] == h.Price {
			return s.URL, nil
		}
	}
	for sub, err := range h.Client.V1Subscriptions.List(ctx, &stripe.SubscriptionListParams{Customer: customer, Status: stripe.String("all")}) {
		if err != nil {
			return "", err
		}
		if sub.Status != "canceled" && sub.Status != "incomplete_expired" {
			return "", errSubscribed
		}
	}
	params := &stripe.CheckoutSessionCreateParams{
		Customer: customer, Mode: stripe.String("subscription"),
		Metadata:   map[string]string{"memoria_price": h.Price},
		LineItems:  []*stripe.CheckoutSessionCreateLineItemParams{{Price: stripe.String(h.Price), Quantity: stripe.Int64(1)}},
		SuccessURL: stripe.String(settings + "?checkout=success"), CancelURL: stripe.String(settings),
	}
	session, err := h.Client.V1CheckoutSessions.Create(ctx, params)
	if err != nil {
		return "", err
	}
	return session.URL, nil
}

func (h Handler) ready() bool {
	return h.Client != nil && h.Secret != "" && h.Price != "" && h.Frontend != ""
}

func hasComplimentary(db *gorm.DB, userID uint) (bool, error) {
	var granted bool
	err := db.Raw("SELECT EXISTS (SELECT 1 FROM complimentary_premium WHERE user_id = ? AND enabled)", userID).Scan(&granted).Error
	return granted, err
}
