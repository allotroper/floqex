package verify

import (
	"time"

	"github.com/allotroper/floqex/api/library/redis"
	goredis "github.com/redis/go-redis/v9"
)

type RedisStore struct {
	RedisClient *redis.RedisClient
	KeyPrefix   string
}

func (s *RedisStore) Set(key string, value string, ttl time.Duration) bool {
	return s.RedisClient.Set(s.KeyPrefix+key, value, ttl)
}

// Only a matching submission consumes a code. Checking and deleting in the
// same operation prevents duplicate submissions and races with a resend.
var consumeCode = goredis.NewScript(`
if redis.call('GET', KEYS[1]) == ARGV[1] then
	return redis.call('DEL', KEYS[1])
end
return 0
`)

func (s *RedisStore) Verify(key, answer string, clear bool) bool {
	if answer == "" {
		return false
	}
	if !clear {
		return s.RedisClient.Get(s.KeyPrefix+key) == answer
	}
	result, err := consumeCode.Run(s.RedisClient.Context, s.RedisClient.Client, []string{s.KeyPrefix + key}, answer).Int()
	return err == nil && result == 1
}
