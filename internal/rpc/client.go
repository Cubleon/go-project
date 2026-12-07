package orderrpc

import (
	"context"
	"fmt"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/rpc/orderpb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Client struct {
	orders orderpb.OrdersClient
}

func NewClient(connection grpc.ClientConnInterface) *Client {
	return &Client{orders: orderpb.NewOrdersClient(connection)}
}

func (c *Client) Create(ctx context.Context, input order.CreateOrderInput) (order.Order, error) {
	value, err := c.orders.Create(ctx, &orderpb.CreateOrderRequest{Items: encodeItems(input.Items)})
	if err != nil {
		return order.Order{}, serviceError(err, order.ErrInvalidOrder)
	}
	return decodeResponse(value)
}

func (c *Client) GetByID(ctx context.Context, id int64) (order.Order, error) {
	value, err := c.orders.Get(ctx, &orderpb.OrderRequest{Id: id})
	if err != nil {
		return order.Order{}, serviceError(err, nil)
	}
	return decodeResponse(value)
}

func (c *Client) List(ctx context.Context) ([]order.Order, error) {
	response, err := c.orders.List(ctx, &emptypb.Empty{})
	if err != nil {
		return nil, serviceError(err, nil)
	}
	values := make([]order.Order, len(response.GetOrders()))
	for i, value := range response.GetOrders() {
		values[i], err = decodeResponse(value)
		if err != nil {
			return nil, err
		}
	}
	return values, nil
}

func (c *Client) UpdateStatus(ctx context.Context, id int64, next order.Status) (order.Order, error) {
	value, err := c.orders.UpdateStatus(ctx, &orderpb.UpdateStatusRequest{Id: id, Status: string(next)})
	if err != nil {
		return order.Order{}, serviceError(err, order.ErrInvalidStatus)
	}
	return decodeResponse(value)
}

func (c *Client) History(ctx context.Context, id int64) ([]order.StatusChange, error) {
	response, err := c.orders.History(ctx, &orderpb.OrderRequest{Id: id})
	if err != nil {
		return nil, serviceError(err, nil)
	}
	return decodeHistory(response.GetHistory()), nil
}

func decodeResponse(value *orderpb.Order) (order.Order, error) {
	result, err := decodeOrder(value)
	if err != nil {
		return order.Order{}, fmt.Errorf("order service returned an out-of-range item quantity for order %d", value.GetId())
	}
	return result, nil
}

func serviceError(err, invalidArgument error) error {
	switch status.Code(err) {
	case codes.InvalidArgument:
		if invalidArgument != nil {
			return invalidArgument
		}
	case codes.NotFound:
		return order.ErrOrderNotFound
	case codes.FailedPrecondition:
		return order.ErrInvalidStatusTransition
	case codes.Canceled:
		return context.Canceled
	case codes.DeadlineExceeded:
		return context.DeadlineExceeded
	}
	return fmt.Errorf("order service RPC: %w", err)
}
