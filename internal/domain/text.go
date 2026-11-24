package domain

import "strings"

// turkishFold maps Turkish letters to their ASCII base, so "İstanbul",
// "istanbul" and "ıstanbul" are the same text.
var turkishFold = strings.NewReplacer(
	"İ", "i", "I", "i", "ı", "i",
	"Ş", "s", "ş", "s", "Ç", "c", "ç", "c",
	"Ğ", "g", "ğ", "g", "Ö", "o", "ö", "o", "Ü", "u", "ü", "u",
)

// FoldText lower-cases s and folds Turkish letters, for matching what a user
// types against names and documents: "Ege Balik" matches "Ege Balık".
func FoldText(s string) string { return strings.ToLower(turkishFold.Replace(s)) }
