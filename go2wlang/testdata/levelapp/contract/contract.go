// Package contract 是 golden 用例的 DTO 包：入口签名与跨边界类型。
package contract

type Status string

type Input struct {
	OrderID string   `json:"order_id"`
	Amount  int64    `json:"amount"`
	Tags    []string `json:"tags"`
	Status  Status   `json:"status"`
}

type Output struct {
	Reservation string `json:"reservation"`
	Charged     bool   `json:"charged"`
}
