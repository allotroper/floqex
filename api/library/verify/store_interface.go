package verify

import "time"

type Store interface {
	Set(key, value string, ttl time.Duration) bool
	Verify(key, answer string, clear bool) bool
}
