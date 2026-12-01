// Package svc 是宿主绑定的包。
package svc

import "context"

func Reserve(ctx context.Context, orderID string, amount int64) (string, error) {
	return "r-" + orderID, nil
}

type Client struct{}

func (Client) Charge(ctx context.Context, reservation string) (bool, error) {
	return reservation != "", nil
}
