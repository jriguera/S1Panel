// Package api is the control API: an HTTP/JSON server on a Unix socket
// or TCP (api.listen) and the client used when s1panel acts as a client. It does not know about the
// daemon: the daemon implements Backend and runs every call in its engine goroutine.
package api
