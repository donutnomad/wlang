// Package flows 是 golden 用例：带结构体入参的入口、宿主包调用、导入别名与同包函数。
package flows

import (
	"context"
	"strings"

	"example.com/levelapp/contract"
	pay "example.com/levelapp/svc"
)

func TypedFlow(ctx context.Context, in contract.Input) (contract.Output, error) {
	if in.Status == "cancelled" {
		return contract.Output{}, nil
	}
	id := strings.ToUpper(in.OrderID)
	reservation, err := pay.Reserve(ctx, id, total(in.Amount, len(in.Tags)))
	if err != nil {
		return contract.Output{}, err
	}
	client := pay.Client{}
	charged, err := client.Charge(ctx, reservation)
	if err != nil {
		return contract.Output{}, err
	}
	return contract.Output{Reservation: reservation, Charged: charged}, nil
}

func MapFlow(ctx context.Context, in map[string]any) (map[string]any, error) {
	out := map[string]any{"approved": in["amount"] == 3.0}
	return out, nil
}

func total(amount int64, n int) int64 {
	return amount * int64(n)
}
