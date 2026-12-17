// Package plural formats user-facing text shared by the server and CLI.
package plural

import "strconv"

func Count(n int, singular, many string) string {
	if n == 1 {
		return "1 " + singular
	}
	return strconv.Itoa(n) + " " + many
}
