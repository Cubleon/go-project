package orderrpc

import (
	"context"
	"errors"
	"log/slog"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/rpc/orderpb"
	"example.com/order-service/internal/service"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Server struct {
	orderpb.UnimplementedOrdersServer
	orders *service.OrderService
	logger *slog.Logger
}

func NewServer(orders *service.OrderService, logger *slog.Logger) *Server {
	return &Server{orders: orders, logger: logger}
}

func (s *Server) Create(ctx context.Context, request *orderpb.CreateOrderRequest) (*orderpb.Order, error) {
	items, err := decodeItems(request.GetItems())
	if err != nil {
		return nil, s.rpcError(ctx, err)
	}
	value, err := s.orders.Create(ctx, order.CreateOrderInput{Items: items})
	if err != nil {
		return nil, s.rpcError(ctx, err)
	}
	return encodeOrder(value), nil
}

func (s *Server) Get(ctx context.Context, request *orderpb.OrderRequest) (*orderpb.Order, error) {
	if request.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "order id must be a positive integer")
	}
	value, err := s.orders.GetByID(ctx, request.GetId())
	if err != nil {
		return nil, s.rpcError(ctx, err)
	}
	return encodeOrder(value), nil
}

func (s *Server) List(ctx context.Context, _ *emptypb.Empty) (*orderpb.ListOrdersResponse, error) {
	values, err := s.orders.List(ctx)
	if err != nil {
		return nil, s.rpcError(ctx, err)
	}
	response := &orderpb.ListOrdersResponse{Orders: make([]*orderpb.Order, len(values))}
	for i, value := range values {
		response.Orders[i] = encodeOrder(value)
	}
	return response, nil
}

func (s *Server) UpdateStatus(ctx context.Context, request *orderpb.UpdateStatusRequest) (*orderpb.Order, error) {
	if request.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "order id must be a positive integer")
	}
	value, err := s.orders.UpdateStatus(ctx, request.GetId(), order.Status(request.GetStatus()))
	if err != nil {
		return nil, s.rpcError(ctx, err)
	}
	return encodeOrder(value), nil
}

func (s *Server) History(ctx context.Context, request *orderpb.OrderRequest) (*orderpb.HistoryResponse, error) {
	if request.GetId() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "order id must be a positive integer")
	}
	history, err := s.orders.History(ctx, request.GetId())
	if err != nil {
		return nil, s.rpcError(ctx, err)
	}
	return &orderpb.HistoryResponse{History: encodeHistory(history)}, nil
}

func (s *Server) rpcError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return status.FromContextError(ctx.Err()).Err()
	}
	switch {
	case errors.Is(err, order.ErrInvalidOrder):
		return status.Error(codes.InvalidArgument, order.ErrInvalidOrder.Error())
	case errors.Is(err, order.ErrInvalidStatus):
		return status.Error(codes.InvalidArgument, order.ErrInvalidStatus.Error())
	case errors.Is(err, order.ErrOrderNotFound):
		return status.Error(codes.NotFound, order.ErrOrderNotFound.Error())
	case errors.Is(err, order.ErrInvalidStatusTransition):
		return status.Error(codes.FailedPrecondition, order.ErrInvalidStatusTransition.Error())
	default:
		s.logger.ErrorContext(ctx, "order operation failed", slog.Any("error", err))
		return status.Error(codes.Internal, "internal server error")
	}
}
