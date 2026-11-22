// Package domain holds Sofra's business rules: aggregates, value objects and
// domain services. It does no I/O and never reads the system clock.
package domain

import (
	"fmt"
	"math"
)

// Money is an amount in kuruş (1 TL = 100 kuruş). Integer amounts keep
// money checks such as wallet >= total exact.
type Money int64

// TL returns a whole-lira amount.
func TL(lira int64) Money { return Money(lira * 100) }

// MoneyFromTRY converts a TL amount from the seed data or a tool input,
// rounded to the nearest kuruş.
func MoneyFromTRY(tl float64) Money { return Money(math.Round(tl * 100)) }

// TRY returns the amount in TL, for JSON output.
func (m Money) TRY() float64 { return float64(m) / 100 }

// Times returns the amount multiplied by a quantity.
func (m Money) Times(qty int) Money { return m * Money(qty) }

func (m Money) String() string {
	return fmt.Sprintf("%d.%02d TL", int64(m)/100, abs(int64(m)%100))
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
