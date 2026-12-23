package server

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"
)

// harmlessKeyOptions are the authorized_keys options that restrict (or allow)
// something dserver does not offer in the first place, such as a terminal or
// a forwarding: a key with them keeps its access.
var harmlessKeyOptions = map[string]bool{
	"agent-forwarding": true, "no-agent-forwarding": true,
	"port-forwarding": true, "no-port-forwarding": true,
	"pty": true, "no-pty": true,
	"user-rc": true, "no-user-rc": true,
	"x11-forwarding": true, "no-x11-forwarding": true,
	"environment": true, "permitlisten": true, "permitopen": true, "tunnel": true,
	"no-touch-required": true, "restrict": true,
}

// checkKeyOptions returns why the options of an authorized_keys entry refuse
// its key to a client at remoteAddress (host:port), or nil. The entry must not
// give more access here than it does with sshd: expiry-time and from are
// evaluated as sshd does, and an entry with an option that dserver can not
// honour (command, cert-authority, verify-required) or does not know is
// refused as a whole.
func checkKeyOptions(options []string, remoteAddress string, now time.Time) error {
	for _, option := range options {
		name, value, _ := strings.Cut(option, "=")
		value = unquoteKeyOption(value)
		switch name = strings.ToLower(name); {
		case name == "expiry-time":
			expiry, err := parseKeyExpiry(value)
			if err != nil {
				return err
			}
			if !now.Before(expiry) {
				return fmt.Errorf("the key expired at %s", expiry.Format(time.DateTime))
			}
		case name == "from":
			if err := checkKeyFrom(value, remoteAddress); err != nil {
				return err
			}
		case !harmlessKeyOptions[name]:
			return fmt.Errorf("dserver does not support the option %q", name)
		}
	}
	return nil
}

func unquoteKeyOption(value string) string {
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		value = value[1 : len(value)-1]
	}
	return strings.ReplaceAll(value, `\"`, `"`)
}

// parseKeyExpiry parses YYYYMMDD[Z] or YYYYMMDDHHMM[SS][Z], in the local time
// zone unless it ends with Z.
func parseKeyExpiry(value string) (time.Time, error) {
	location := time.Local
	digits := strings.TrimRight(value, "Zz")
	if len(value)-len(digits) == 1 {
		location = time.UTC
	}
	for _, layout := range []string{"20060102", "200601021504", "20060102150405"} {
		if len(value)-len(digits) <= 1 && len(digits) == len(layout) {
			if expiry, err := time.ParseInLocation(layout, digits, location); err == nil {
				return expiry, nil
			}
		}
	}
	return time.Time{}, fmt.Errorf("invalid expiry-time %q", value)
}

// checkKeyFrom checks the client's address against the comma-separated
// patterns of a from option: addresses with the wildcards * and ?, and CIDR
// blocks, each negated by a leading '!'. A host name pattern matches nothing,
// as with sshd's default "UseDNS no".
func checkKeyFrom(patterns, remoteAddress string) error {
	remote, err := netip.ParseAddrPort(remoteAddress)
	if err != nil {
		return fmt.Errorf("the key is limited to %q and the client's address %q is unknown", patterns, remoteAddress)
	}
	address := remote.Addr().Unmap().WithZone("")
	matched := false
	for entry := range strings.SplitSeq(patterns, ",") {
		pattern, negated := strings.CutPrefix(strings.TrimSpace(entry), "!")
		if !matchesAddress(pattern, address) {
			// A pattern that excludes addresses must not be skipped
			// because it can not be read.
			if negated && strings.Contains(pattern, "/") {
				if _, err := netip.ParsePrefix(pattern); err != nil {
					return fmt.Errorf("invalid from pattern %q", pattern)
				}
			}
			continue
		}
		if negated {
			return errors.New("the client's address is excluded by the from option")
		}
		matched = true
	}
	if !matched {
		return errors.New("the client's address does not match the from option")
	}
	return nil
}

func matchesAddress(pattern string, address netip.Addr) bool {
	if strings.Contains(pattern, "/") {
		prefix, err := netip.ParsePrefix(pattern)
		return err == nil && prefix.Contains(address)
	}
	if literal, err := netip.ParseAddr(pattern); err == nil {
		return literal.Unmap() == address
	}
	return matchesWildcards(strings.ToLower(pattern), address.String())
}

// matchesWildcards matches text against pattern, where * stands for any
// number of characters and ? for one.
func matchesWildcards(pattern, text string) bool {
	star, resume := -1, 0
	p, t := 0, 0
	for t < len(text) {
		switch {
		case p < len(pattern) && pattern[p] == '*':
			star, resume = p, t
			p++
		case p < len(pattern) && (pattern[p] == '?' || pattern[p] == text[t]):
			p++
			t++
		case star >= 0:
			resume++
			p, t = star+1, resume
		default:
			return false
		}
	}
	return strings.Trim(pattern[p:], "*") == ""
}
