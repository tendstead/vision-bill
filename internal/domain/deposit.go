package domain

import "regexp"

var depositName = regexp.MustCompile(`(?i)\b(?:(?:ein|mehr)weg-?)?pfand\b|\bdeposit\b`)

func isDepositRow(item LineItem) bool {
	return item.SpendingCategory == "deposit" || item.SpendingCategory == "unknown" && depositName.MatchString(item.Description)
}

// AttachDeposits joins each deposit row to the item printed directly above it.
// Receipts print the deposit below its product. Several deposit rows in a
// sequence do not tell which product each one belongs to, so they stay
// separate, as do returned deposits.
func AttachDeposits(items []LineItem) []LineItem {
	out := make([]LineItem, 0, len(items))
	for i, item := range items {
		single := i > 0 && isDepositRow(item) && !isDepositRow(items[i-1]) &&
			(i+1 == len(items) || !isDepositRow(items[i+1]))
		if single && item.TotalPrice.IsPositive() {
			if above := &out[len(out)-1]; above.TotalPrice.IsPositive() && above.Deposit.IsZero() {
				above.Deposit = item.TotalPrice
				continue
			}
		}
		out = append(out, item)
	}
	return out
}
