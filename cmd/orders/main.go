package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"math"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/order-service/internal/repository/postgres"
	orderrpc "example.com/order-service/internal/rpc"
	"example.com/order-service/internal/rpc/orderpb"
	"example.com/order-service/internal/service"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

func main() {
	healthTarget := flag.String("healthcheck", "", "check the Orders gRPC service at host:port and exit")
	flag.Parse()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	if *healthTarget == "" {
		err = run(ctx, logger)
	} else {
		err = checkHealth(ctx, *healthTarget)
	}
	if err != nil {
		logger.Error("order service stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger) error {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	startup, cancel := context.WithTimeout(ctx, 5*time.Second)
	db, err := postgres.Open(startup, databaseURL)
	cancel()
	if err != nil {
		return err
	}
	defer db.Close()

	address := os.Getenv("GRPC_ADDR")
	if address == "" {
		address = "127.0.0.1:50051"
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("listen for gRPC: %w", err)
	}
	defer listener.Close()
	// Match the gRPC send limit for orders submitted through the REST gateway.
	server := grpc.NewServer(grpc.MaxRecvMsgSize(math.MaxInt32))
	orders := service.NewOrderService(postgres.NewOrderRepository(db))
	orderpb.RegisterOrdersServer(server, orderrpc.NewServer(orders, logger))
	readiness := health.NewServer()
	healthpb.RegisterHealthServer(server, readiness)
	readiness.SetServingStatus(orderpb.Orders_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)

	logger.Info("starting order gRPC server", slog.String("address", listener.Addr().String()))
	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	select {
	case err := <-result:
		server.Stop()
		return err
	case <-ctx.Done():
	}

	readiness.Shutdown()
	stopped := make(chan struct{})
	go func() {
		server.GracefulStop()
		close(stopped)
	}()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case <-stopped:
		if err := <-result; err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			return err
		}
		logger.Info("order gRPC server shut down")
		return nil
	case <-timer.C:
		server.Stop()
		return errors.New("shutdown order gRPC server: timeout")
	}
}

func checkHealth(ctx context.Context, target string) error {
	connection, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithNoProxy())
	if err != nil {
		return err
	}
	defer connection.Close()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	result, err := healthpb.NewHealthClient(connection).Check(ctx, &healthpb.HealthCheckRequest{Service: orderpb.Orders_ServiceDesc.ServiceName})
	if err != nil {
		return err
	}
	if result.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return fmt.Errorf("order service health: %s", result.GetStatus())
	}
	return nil
}
