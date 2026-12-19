package billing

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"memoria/internal/domain/model"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"
)

func (h Handler) SetComplimentary(c echo.Context) error {
	actor, ok := c.Get("user").(*model.User)
	if !ok || actor == nil || actor.Role != "admin" {
		return c.NoContent(http.StatusForbidden)
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 63)
	if err != nil || id == 0 {
		return c.NoContent(http.StatusBadRequest)
	}
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.Bind(&input); err != nil || input.Enabled == nil {
		return c.NoContent(http.StatusBadRequest)
	}
	ctx := c.Request().Context()
	err = h.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var target uint
		if err := tx.Raw("SELECT id FROM users WHERE id = ? FOR UPDATE", id).Row().Scan(&target); err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO complimentary_premium (user_id, enabled, updated_by)
 VALUES (?, ?, ?)
 ON CONFLICT (user_id) DO UPDATE SET enabled = EXCLUDED.enabled,
 updated_by = EXCLUDED.updated_by, updated_at = CURRENT_TIMESTAMP
 WHERE complimentary_premium.enabled IS DISTINCT FROM EXCLUDED.enabled`, target, *input.Enabled, actor.ID).Error
	})
	if errors.Is(err, sql.ErrNoRows) {
		return c.NoContent(http.StatusNotFound)
	}
	if err != nil {
		return c.NoContent(http.StatusInternalServerError)
	}
	return c.NoContent(http.StatusNoContent)
}
