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

// MaxInputTRY is the largest TL amount a tool input may carry. Anything
// larger is a mistake, and converting it to int64 kuruş could overflow.
const MaxInputTRY = 1_000_000_000

// ErrAmountOutOfRange means a TL amount from a tool input is not a finite
// number within ±MaxInputTRY.
var ErrAmountOutOfRange = fmt.Errorf("amount must be a number between -%d and %d TL", MaxInputTRY, MaxInputTRY)

// ParseTRY converts a TL amount from a tool input to Money. Unlike
// MoneyFromTRY it refuses values that cannot be converted safely.
func ParseTRY(tl float64) (Money, error) {
	if math.IsNaN(tl) || math.Abs(tl) > MaxInputTRY {
		return 0, fmt.Errorf("%w: got %g", ErrAmountOutOfRange, tl)
	}
	return MoneyFromTRY(tl), nil
}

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
