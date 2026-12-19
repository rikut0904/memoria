package billing

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/stripe/stripe-go/v82"
	"github.com/stripe/stripe-go/v82/webhook"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Handler struct {
	Client        *stripe.Client
	Frontend      string
	DB            *gorm.DB
	Secret, Price string
	Retrieve      func(context.Context, string, *stripe.SubscriptionRetrieveParams) (*stripe.Subscription, error)
}

type customer struct {
	CustomerID string
	UserID     uint
}
type subscription struct {
	SubscriptionID    string
	CustomerID        string
	Status            string
	CurrentPeriodEnd  time.Time
	CancelAtPeriodEnd bool
}

func (h Handler) Webhook(c echo.Context) error {
	if h.Secret == "" || h.Price == "" || h.Retrieve == nil {
		return c.NoContent(503)
	}
	r := c.Request()
	body, err := io.ReadAll(http.MaxBytesReader(c.Response(), r.Body, 1<<20))
	if err != nil {
		return c.NoContent(400)
	}
	event, err := webhook.ConstructEvent(body, r.Header.Get("Stripe-Signature"), h.Secret)
	if err != nil || event.Data == nil {
		return c.NoContent(400)
	}
	switch event.Type {
	case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted", "customer.subscription.paused", "customer.subscription.resumed":
	default:
		return c.NoContent(204)
	}
	var ref struct {
		ID       string
		Customer string
	}
	if json.Unmarshal(event.Data.Raw, &ref) != nil || !strings.HasPrefix(ref.ID, "sub_") || ref.Customer == "" {
		return c.NoContent(400)
	}
	ctx := r.Context()
	err = h.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Serialize refreshes per customer and read Stripe's current state so a
		// delayed notification cannot restore an already canceled subscription.
		var owner customer
		err := tx.Table("billing_customers").Clauses(clause.Locking{Strength: "UPDATE"}).Where("customer_id = ?", ref.Customer).Take(&owner).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		lookup, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		s, err := h.Retrieve(lookup, ref.ID, nil)
		if err != nil {
			return err
		}
		row, err := project(s, ref.ID, ref.Customer, h.Price)
		if err != nil {
			return err
		}
		if row == nil {
			return tx.Exec("DELETE FROM billing_subscriptions WHERE subscription_id = ? AND customer_id = ?", ref.ID, ref.Customer).Error
		}
		return tx.Table("billing_subscriptions").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "subscription_id"}}, DoUpdates: clause.AssignmentColumns([]string{"status", "current_period_end", "cancel_at_period_end"})}).Create(row).Error
	})
	if err != nil {
		return c.NoContent(500)
	}
	return c.NoContent(204)
}

func project(s *stripe.Subscription, id, customerID, price string) (*subscription, error) {
	if s == nil || s.ID != id || s.Customer == nil || s.Customer.ID != customerID || s.Items == nil || s.Items.HasMore || s.Status == "" {
		return nil, errors.New("invalid subscription")
	}
	for _, item := range s.Items.Data {
		if item != nil && item.Price != nil && item.Price.ID == price {
			return &subscription{id, customerID, string(s.Status), time.Unix(item.CurrentPeriodEnd, 0).UTC(), s.CancelAtPeriodEnd}, nil
		}
	}
	return nil, nil
}

type Status struct {
	Complimentary bool       `json:"complimentary"`
	Plan          string     `json:"plan"`
	Status        string     `json:"status"`
	End           *time.Time `json:"current_period_end"`
	Cancel        bool       `json:"cancel_at_period_end"`
}

func (s subscription) status(now time.Time) Status {
	if s.Status == "" {
		return Status{Plan: "free", Status: "none"}
	}
	plan := "free"
	if (s.Status == "active" || s.Status == "trialing") && s.CurrentPeriodEnd.After(now) {
		plan = "premium"
	}
	return Status{Plan: plan, Status: s.Status, End: &s.CurrentPeriodEnd, Cancel: s.CancelAtPeriodEnd}
}

// Statuses returns the current entitlement per customer in one query.
// A nil user ID is reserved for the administrator's user list.
func (h Handler) Statuses(ctx context.Context, userID *uint) (map[uint]Status, error) {
	now := time.Now()
	var rows []struct {
		UserID            uint
		Status            string
		CurrentPeriodEnd  time.Time
		CancelAtPeriodEnd bool
	}
	q := h.DB.WithContext(ctx).Table("billing_subscriptions AS s").
		Select("DISTINCT ON (b.user_id) b.user_id, s.status, s.current_period_end, s.cancel_at_period_end").
		Joins("JOIN billing_customers AS b ON b.customer_id = s.customer_id")
	if userID != nil {
		q = q.Where("b.user_id = ?", *userID)
	}
	err := q.Order("b.user_id, (s.status IN ('active','trialing') AND s.current_period_end > CURRENT_TIMESTAMP) DESC").
		Order("s.status NOT IN ('canceled','incomplete_expired') DESC, s.current_period_end DESC, s.subscription_id DESC").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	result := make(map[uint]Status, len(rows))
	for _, r := range rows {
		s := subscription{Status: r.Status, CurrentPeriodEnd: r.CurrentPeriodEnd, CancelAtPeriodEnd: r.CancelAtPeriodEnd}
		result[r.UserID] = s.status(now)
	}
	var granted []uint
	grants := h.DB.WithContext(ctx).Table("complimentary_premium").Where("enabled")
	if userID != nil {
		grants = grants.Where("user_id = ?", *userID)
	}
	if err := grants.Pluck("user_id", &granted).Error; err != nil {
		return nil, err
	}
	for _, id := range granted {
		status := result[id]
		if status.Status == "" {
			status.Status = "none"
		}
		status.Plan = "premium"
		status.Complimentary = true
		result[id] = status
	}
	return result, nil
}

func (h Handler) Get(c echo.Context, userID uint) error {
	statuses, err := h.Statuses(c.Request().Context(), &userID)
	if err != nil {
		return c.NoContent(500)
	}
	status, ok := statuses[userID]
	if !ok {
		status = Status{Plan: "free", Status: "none"}
	}
	c.Response().Header().Set("Cache-Control", "private, no-store")
	return c.JSON(http.StatusOK, struct {
		Status
		Enabled bool `json:"enabled"`
	}{status, h.ready()})
}
