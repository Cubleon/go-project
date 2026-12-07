package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	_ "github.com/lib/pq"

	"example.com/order-service/internal/order"
)

type OrderRepository struct {
	db *sql.DB
}

func NewOrderRepository(db *sql.DB) *OrderRepository {
	return &OrderRepository{db: db}
}

func Open(ctx context.Context, databaseURL string) (*sql.DB, error) {
	db, err := sql.Open("postgres", databaseURL)
	if err != nil {
		return nil, fmt.Errorf("open PostgreSQL: %w", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping PostgreSQL: %w", err)
	}
	return db, nil
}

func (r *OrderRepository) Create(ctx context.Context, value order.Order) (order.Order, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return order.Order{}, fmt.Errorf("begin create order: %w", err)
	}
	defer tx.Rollback()

	const insertOrder = `INSERT INTO orders (total_price, status, created_at) VALUES ($1, $2, $3) RETURNING id`
	err = tx.QueryRowContext(ctx, insertOrder, value.TotalPrice, value.Status, value.CreatedAt).Scan(&value.ID)
	if err != nil {
		return order.Order{}, fmt.Errorf("insert order: %w", err)
	}
	const insertItem = `INSERT INTO order_items (order_id, position, name, quantity, price) VALUES ($1, $2, $3, $4, $5)`
	for i, item := range value.Items {
		if _, err := tx.ExecContext(ctx, insertItem, value.ID, i+1, item.Name, item.Quantity, item.Price); err != nil {
			return order.Order{}, fmt.Errorf("insert order item %d: %w", i+1, err)
		}
	}
	for _, change := range value.History {
		if err := insertStatus(ctx, tx, value.ID, change); err != nil {
			return order.Order{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return order.Order{}, fmt.Errorf("commit create order: %w", err)
	}
	return value, nil
}

// Aggregate positions and history independently so each order is returned in a single row.
const selectOrders = `
	SELECT o.id, o.total_price, o.status, o.created_at,
	       COALESCE((SELECT json_agg(json_build_object('name', i.name, 'quantity', i.quantity, 'price', i.price) ORDER BY i.position)
	                 FROM order_items i WHERE i.order_id = o.id), '[]'::json),
	       COALESCE((SELECT json_agg(json_build_object('status', h.status, 'changed_at', h.changed_at) ORDER BY h.id)
	                 FROM order_status_history h WHERE h.order_id = o.id), '[]'::json)
	FROM orders o`

type scanner interface {
	Scan(dest ...any) error
}

func scanOrder(row scanner) (order.Order, error) {
	var value order.Order
	var items, history []byte
	if err := row.Scan(&value.ID, &value.TotalPrice, &value.Status, &value.CreatedAt, &items, &history); err != nil {
		return order.Order{}, err
	}
	if err := json.Unmarshal(items, &value.Items); err != nil {
		return order.Order{}, fmt.Errorf("decode order items: %w", err)
	}
	if err := json.Unmarshal(history, &value.History); err != nil {
		return order.Order{}, fmt.Errorf("decode order history: %w", err)
	}
	value.CreatedAt = value.CreatedAt.UTC()
	for i := range value.History {
		value.History[i].ChangedAt = value.History[i].ChangedAt.UTC()
	}
	return value, nil
}

func (r *OrderRepository) GetByID(ctx context.Context, id int64) (order.Order, error) {
	value, err := scanOrder(r.db.QueryRowContext(ctx, selectOrders+` WHERE o.id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return order.Order{}, order.ErrOrderNotFound
	}
	if err != nil {
		return order.Order{}, fmt.Errorf("get order: %w", err)
	}
	return value, nil
}

func (r *OrderRepository) List(ctx context.Context) ([]order.Order, error) {
	rows, err := r.db.QueryContext(ctx, selectOrders+` ORDER BY o.id`)
	if err != nil {
		return nil, fmt.Errorf("list orders: %w", err)
	}
	defer rows.Close()
	values := make([]order.Order, 0)
	for rows.Next() {
		value, err := scanOrder(rows)
		if err != nil {
			return nil, fmt.Errorf("read listed order: %w", err)
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read order list: %w", err)
	}
	return values, nil
}

func (r *OrderRepository) ChangeStatus(ctx context.Context, id int64, transition func(order.Order) (order.StatusChange, error)) (order.Order, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return order.Order{}, fmt.Errorf("begin change order status: %w", err)
	}
	defer tx.Rollback()

	// Read the history in a fresh statement after acquiring the row lock.
	err = tx.QueryRowContext(ctx, `SELECT id FROM orders WHERE id = $1 FOR UPDATE`, id).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return order.Order{}, order.ErrOrderNotFound
	}
	if err != nil {
		return order.Order{}, fmt.Errorf("lock order: %w", err)
	}
	value, err := scanOrder(tx.QueryRowContext(ctx, selectOrders+` WHERE o.id = $1`, id))
	if err != nil {
		return order.Order{}, fmt.Errorf("read locked order: %w", err)
	}
	change, err := transition(value)
	if err != nil {
		return order.Order{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE orders SET status = $1 WHERE id = $2`, change.Status, id); err != nil {
		return order.Order{}, fmt.Errorf("update order status: %w", err)
	}
	if err := insertStatus(ctx, tx, id, change); err != nil {
		return order.Order{}, err
	}
	if err := tx.Commit(); err != nil {
		return order.Order{}, fmt.Errorf("commit order status: %w", err)
	}
	value.Status = change.Status
	value.History = append(value.History, change)
	return value, nil
}

func insertStatus(ctx context.Context, tx *sql.Tx, id int64, change order.StatusChange) error {
	const query = `INSERT INTO order_status_history (order_id, status, changed_at) VALUES ($1, $2, $3)`
	if _, err := tx.ExecContext(ctx, query, id, change.Status, change.ChangedAt); err != nil {
		return fmt.Errorf("insert status history: %w", err)
	}
	return nil
}
