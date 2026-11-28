package orm

// Must returns value when err is nil and panics with err otherwise.
// Use it to initialize tables and queries with fixed definitions.
func Must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}
