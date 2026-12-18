// Package secret holds the type for values that must never be logged, audited
// or returned: a Value prints as [hidden] everywhere except Reveal.
package secret

import (
	"fmt"
	"log/slog"
)

// Hidden is what a Value prints as.
const Hidden = "[hidden]"

// Value is a secret string.
type Value struct{ value string }

// New returns a Value holding s.
func New(s string) Value { return Value{s} }

// Reveal returns the secret. Call it only where the value is used, such as
// when sending it on the plugin's own connection or saving it to the keychain.
func (v Value) Reveal() string { return v.value }

func (Value) String() string { return Hidden }

func (Value) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(Hidden)) }

func (Value) GoString() string { return Hidden }

func (Value) LogValue() slog.Value { return slog.StringValue(Hidden) }

func (Value) MarshalJSON() ([]byte, error) { return []byte(`"` + Hidden + `"`), nil }
