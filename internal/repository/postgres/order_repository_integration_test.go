package postgres_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"os/exec"
	"testing"
	"time"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/postgres"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/require"
)

func testDatabase(t *testing.T) (*sql.DB, func(...string)) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	admin, err := postgres.Open(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, admin.Close()) })
	var suffix [8]byte
	_, err = rand.Read(suffix[:])
	require.NoError(t, err)
	schema := "orders_test_" + hex.EncodeToString(suffix[:])
	_, err = admin.ExecContext(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := admin.ExecContext(cleanup, "DROP SCHEMA "+schema+" CASCADE")
		require.NoError(t, err)
	})

	location, err := url.Parse(dsn)
	require.NoError(t, err)
	params := location.Query()
	params.Set("search_path", schema)
	location.RawQuery = params.Encode()
	db, err := postgres.Open(ctx, location.String())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	migrate := func(direction ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		args := append([]string{"-path", "../../../migrations", "-database", location.String()}, direction...)
		output, err := exec.CommandContext(ctx, "migrate", args...).CombinedOutput()
		require.NoError(t, err, "%s", output)
	}
	return db, migrate
}

func TestMigrations(t *testing.T) {
	db, migrate := testDatabase(t)
	ctx := context.Background()
	migrate("up")
	_, err := db.ExecContext(ctx, `INSERT INTO orders (total_price, status, created_at) VALUES (100, 'new', now())`)
	require.NoError(t, err)
	migrate("up")
	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM orders`).Scan(&count))
	require.Equal(t, 1, count)
	migrate("down", "1")
	for _, table := range []string{"orders", "order_items", "order_status_history"} {
		var exists bool
		require.NoError(t, db.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists))
		require.False(t, exists)
	}
	migrate("up")
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM orders`).Scan(&count))
	require.Zero(t, count)
}

func TestPostgreSQLOrderLifecycle(t *testing.T) {
	db, migrate := testDatabase(t)
	migrate("up")
	ctx := context.Background()
	orders := service.NewOrderService(postgres.NewOrderRepository(db))
	values, err := orders.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []order.Order{}, values)
	_, err = orders.GetByID(ctx, 1000)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
	_, err = orders.UpdateStatus(ctx, 1000, order.StatusProcessing)
	require.ErrorIs(t, err, order.ErrOrderNotFound)

	items := []order.Item{{Name: "Mouse", Quantity: 2, Price: 300}, {Name: "Keyboard", Quantity: 1, Price: 700}}
	first, err := orders.Create(ctx, order.CreateOrderInput{Items: items})
	require.NoError(t, err)
	require.EqualValues(t, 1300, first.TotalPrice)
	second, err := orders.Create(ctx, order.CreateOrderInput{Items: items[:1]})
	require.NoError(t, err)
	stored, err := orders.GetByID(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, first, stored)
	values, err = orders.List(ctx)
	require.NoError(t, err)
	require.Equal(t, []order.Order{first, second}, values)
	_, err = orders.UpdateStatus(ctx, first.ID, order.StatusCompleted)
	require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
	for _, next := range []order.Status{order.StatusProcessing, order.StatusCompleted} {
		_, err := orders.UpdateStatus(ctx, first.ID, next)
		require.NoError(t, err)
	}
	history, err := orders.History(ctx, first.ID)
	require.NoError(t, err)
	require.Len(t, history, 3)
	require.Equal(t, []order.Status{order.StatusNew, order.StatusProcessing, order.StatusCompleted},
		[]order.Status{history[0].Status, history[1].Status, history[2].Status})
	require.False(t, history[1].ChangedAt.Before(history[0].ChangedAt))
	require.False(t, history[2].ChangedAt.Before(history[1].ChangedAt))
}

func TestPostgreSQLRollbacks(t *testing.T) {
	db, migrate := testDatabase(t)
	migrate("up")
	ctx := context.Background()
	repository := postgres.NewOrderRepository(db)
	input := order.CreateOrderInput{Items: []order.Item{{Name: "Mouse", Quantity: 1, Price: 300}}}
	now := time.Now().UTC().Truncate(time.Microsecond)
	_, err := repository.Create(ctx, order.Order{
		Items: input.Items, TotalPrice: 300, Status: order.StatusNew, CreatedAt: now,
		History: []order.StatusChange{{Status: "invalid", ChangedAt: now}},
	})
	require.Error(t, err)
	for _, table := range []string{"orders", "order_items", "order_status_history"} {
		var count int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
		require.Zero(t, count)
	}

	orders := service.NewOrderService(repository)
	created, err := orders.Create(ctx, input)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `ALTER TABLE order_status_history ADD CHECK (status <> 'processing')`)
	require.NoError(t, err)
	_, err = orders.UpdateStatus(ctx, created.ID, order.StatusProcessing)
	require.Error(t, err)
	stored, err := orders.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, created, stored)
}

func TestPostgreSQLConcurrentTransition(t *testing.T) {
	db, migrate := testDatabase(t)
	migrate("up")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	orders := service.NewOrderService(postgres.NewOrderRepository(db))
	other := service.NewOrderService(postgres.NewOrderRepository(db))
	created, err := orders.Create(ctx, order.CreateOrderInput{Items: []order.Item{{Name: "Mouse", Quantity: 1, Price: 300}}})
	require.NoError(t, err)
	_, err = orders.UpdateStatus(ctx, created.ID, order.StatusProcessing)
	require.NoError(t, err)

	start := make(chan struct{})
	results := make(chan error, 2)
	go func() {
		<-start
		_, err := orders.UpdateStatus(ctx, created.ID, order.StatusCompleted)
		results <- err
	}()
	go func() {
		<-start
		_, err := other.UpdateStatus(ctx, created.ID, order.StatusCancelled)
		results <- err
	}()
	close(start)
	successes := 0
	for i := 0; i < 2; i++ {
		if err := <-results; err == nil {
			successes++
		} else {
			require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
		}
	}
	require.Equal(t, 1, successes)
	stored, err := orders.GetByID(ctx, created.ID)
	require.NoError(t, err)
	require.Len(t, stored.History, 3)
	require.Equal(t, stored.Status, stored.History[2].Status)
}
