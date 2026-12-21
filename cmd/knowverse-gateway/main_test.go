package main

import "testing"

func TestValidateDevelopmentAddress(t *testing.T) {
	tests := []struct {
		name             string
		address          string
		allowClusterBind bool
		wantErr          bool
	}{
		{name: "loopback IPv4", address: "127.0.0.1:8080"},
		{name: "loopback IPv6", address: "[::1]:8080"},
		{name: "wildcard without cluster opt-in", address: ":8080", wantErr: true},
		{name: "wildcard with cluster opt-in", address: ":8080", allowClusterBind: true},
		{name: "unspecified address with cluster opt-in", address: "0.0.0.0:8080", allowClusterBind: true},
		{name: "specific non-loopback address", address: "192.0.2.1:8080", allowClusterBind: true, wantErr: true},
		{name: "malformed address", address: "8080", allowClusterBind: true, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateDevelopmentAddress(test.address, test.allowClusterBind)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateDevelopmentAddress(%q, %t) error = %v, wantErr %t",
					test.address, test.allowClusterBind, err, test.wantErr)
			}
		})
	}
}
