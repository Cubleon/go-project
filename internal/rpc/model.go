package orderrpc

import (
	"example.com/order-service/internal/order"
	"example.com/order-service/internal/rpc/orderpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func encodeItems(items []order.Item) []*orderpb.Item {
	result := make([]*orderpb.Item, len(items))
	for i, item := range items {
		result[i] = &orderpb.Item{Name: item.Name, Quantity: int64(item.Quantity), Price: item.Price}
	}
	return result
}

func decodeItems(items []*orderpb.Item) ([]order.Item, error) {
	result := make([]order.Item, len(items))
	for i, item := range items {
		quantity := int(item.GetQuantity())
		if int64(quantity) != item.GetQuantity() {
			return nil, order.ErrInvalidOrder
		}
		result[i] = order.Item{Name: item.GetName(), Quantity: quantity, Price: item.GetPrice()}
	}
	return result, nil
}

func encodeHistory(history []order.StatusChange) []*orderpb.StatusChange {
	result := make([]*orderpb.StatusChange, len(history))
	for i, change := range history {
		result[i] = &orderpb.StatusChange{Status: string(change.Status), ChangedAt: timestamppb.New(change.ChangedAt)}
	}
	return result
}

func decodeHistory(history []*orderpb.StatusChange) []order.StatusChange {
	result := make([]order.StatusChange, len(history))
	for i, change := range history {
		result[i] = order.StatusChange{Status: order.Status(change.GetStatus()), ChangedAt: change.GetChangedAt().AsTime()}
	}
	return result
}

func encodeOrder(value order.Order) *orderpb.Order {
	return &orderpb.Order{
		Id: value.ID, Items: encodeItems(value.Items), TotalPrice: value.TotalPrice, Status: string(value.Status),
		CreatedAt: timestamppb.New(value.CreatedAt), History: encodeHistory(value.History),
	}
}

func decodeOrder(value *orderpb.Order) (order.Order, error) {
	items, err := decodeItems(value.GetItems())
	if err != nil {
		return order.Order{}, err
	}
	return order.Order{
		ID: value.GetId(), Items: items, TotalPrice: value.GetTotalPrice(), Status: order.Status(value.GetStatus()),
		CreatedAt: value.GetCreatedAt().AsTime(), History: decodeHistory(value.GetHistory()),
	}, nil
}
