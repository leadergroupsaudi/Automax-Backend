package utils

import "strings"

// MaskContact hides a phone number or an email address so it is safe to write to logs.
//
//	phone: only the last 3 characters are kept   +966501234567 -> ***********567
//	email: first letter and the domain are kept   john@mail.com -> j***@mail.com
//
// Anything of 3 characters or fewer is fully masked ("***").
func MaskContact(contact string) string {
	if at := strings.Index(contact, "@"); at > 0 {
		return string([]rune(contact)[:1]) + "***" + contact[at:]
	}
	r := []rune(contact)
	if len(r) <= 3 {
		return "***"
	}
	return strings.Repeat("*", len(r)-3) + string(r[len(r)-3:])
}
