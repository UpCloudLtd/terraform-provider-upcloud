package tfconv

import "reflect"

// EmptyBody reports whether a request body has no field set. The generated update skips such a body:
// the API need not accept an empty PATCH, and it changes nothing.
func EmptyBody(body any) bool { return reflect.ValueOf(body).IsZero() }
