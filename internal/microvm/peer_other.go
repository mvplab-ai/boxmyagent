//go:build !linux

package microvm

import "net"

func trustedPeer(net.Conn) bool { return false }
