package store

import (
	"database/sql"
	"errors"
	"time"
)

func (s *Store) ListOrders(limit, offset int) (Page[Order], error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var total int64
	if err := s.db.QueryRow("SELECT COUNT(*) FROM orders").Scan(&total); err != nil {
		return Page[Order]{}, err
	}
	rows, err := s.db.Query(`SELECT id, recipient_id, recipient_name, plan_id, plan_name, amount_cents,
		currency, status, note, created_at, paid_at FROM orders ORDER BY id DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return Page[Order]{}, err
	}
	defer rows.Close()
	items := []Order{}
	for rows.Next() {
		var o Order
		var planID sql.NullInt64
		var created string
		var paid sql.NullString
		if err := rows.Scan(&o.ID, &o.RecipientID, &o.RecipientName, &planID, &o.PlanName, &o.AmountCents,
			&o.Currency, &o.Status, &o.Note, &created, &paid); err != nil {
			return Page[Order]{}, err
		}
		if planID.Valid {
			v := planID.Int64
			o.PlanID = &v
		}
		o.CreatedAt = parseTime(created)
		o.PaidAt = scanNullTime(paid)
		items = append(items, o)
	}
	return Page[Order]{Items: items, Total: total, Limit: limit, Offset: offset}, rows.Err()
}

func (s *Store) UpdateOrderStatus(id int64, status string) error {
	if status != "paid" && status != "refunded" && status != "pending" {
		return errors.New("invalid order status")
	}
	var paid any
	if status == "paid" {
		paid = formatTime(time.Now())
	}
	res, err := s.db.Exec("UPDATE orders SET status = ?, paid_at = ? WHERE id = ?", status, paid, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
