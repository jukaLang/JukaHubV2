package main

import (
	"context"

	"github.com/grandcat/zeroconf"
)

// browseMDNS starts one mDNS browse. ipv4Only joins only the IPv4 group.
// The returned channel closes when ctx ends or the browse fails.
func browseMDNS(ctx context.Context, service, domain string, ipv4Only bool) (<-chan *zeroconf.ServiceEntry, error) {
	var (
		resolver *zeroconf.Resolver
		err      error
	)
	if ipv4Only {
		resolver, err = zeroconf.NewResolver(zeroconf.SelectIPTraffic(zeroconf.IPv4))
	} else {
		resolver, err = zeroconf.NewResolver(nil)
	}
	if err != nil {
		return nil, err
	}
	inner := make(chan *zeroconf.ServiceEntry, 16)
	out := make(chan *zeroconf.ServiceEntry, 8)
	go func() {
		defer close(out)
		for e := range inner {
			if e == nil {
				continue
			}
			select {
			case out <- e:
			case <-ctx.Done():
				return
			}
		}
	}()
	if err := resolver.Browse(ctx, service, domain, inner); err != nil {
		return nil, err
	}
	return out, nil
}
