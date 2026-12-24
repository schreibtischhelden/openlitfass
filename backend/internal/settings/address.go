package settings

import (
	"context"
	"errors"
	"net"
)

// Address is a listen address of serve, checked by Resolve.
type Address struct {
	// Source is the flag or OL_ variable the value comes from.
	Source string
	Value  string
	// Optional says that an empty value switches the listener off.
	Optional bool
}

// checkAddresses records the addresses that are not host:port in r, so
// that serve rejects them before it builds the site.
func checkAddresses(r *resolver, addresses []Address) {
	for _, a := range addresses {
		if a.Value == "" && a.Optional {
			continue
		}
		_, port, err := net.SplitHostPort(a.Value)
		if err == nil {
			_, err = net.DefaultResolver.LookupPort(context.Background(), "tcp", port)
		}
		if err != nil {
			r.fail(a.Source, a.Value, errors.New("want host:port, such as :8080 or 127.0.0.1:8080"))
		}
	}
}
