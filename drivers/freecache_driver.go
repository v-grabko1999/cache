package drivers

import (
	"bytes"
	"errors"

	"github.com/coocood/freecache"

	"github.com/v-grabko1999/cache"
)

// NewFreeCacheDriver створює драйвер із наявним екземпляром FreeCache.
func NewFreeCacheDriver(ch *freecache.Cache) cache.CacheDriver {
	return &FreeCacheDriver{ch}
}

// FreeCacheDriver адаптує freecache.Cache до cache.CacheDriver.
type FreeCacheDriver struct {
	ch *freecache.Cache
}

var (
	// ErrInvalidData зарезервовано для повідомлень про пошкоджені дані.
	ErrInvalidData = errors.New("invalid storage data")
)

// Get повертає копію значення.
func (rt *FreeCacheDriver) Get(key []byte) (val []byte, exist bool, err error) {
	val, err = rt.ch.Get(key)
	if err != nil {
		if errors.Is(err, freecache.ErrNotFound) {
			err = nil
			exist = false
		}
		return
	}
	exist = true
	return
}

// Set зберігає значення зі строком дії в секундах.
func (rt *FreeCacheDriver) Set(key []byte, val []byte, expiriesSecond int) error {
	return rt.ch.Set(key, val, expiriesSecond)
}

// Del видаляє запис за ключем.
func (rt *FreeCacheDriver) Del(key []byte) error {
	rt.ch.Del(key)
	return nil
}

// Clear видаляє всі записи з пам’яті.
func (rt *FreeCacheDriver) Clear() error {
	rt.ch.Clear()
	return nil
}

// Close завершується одразу, оскільки FreeCache зберігає дані в пам’яті.
func (rt *FreeCacheDriver) Close() error {
	return nil
}

// CompareAndSwap звіряє та замінює значення під блокуванням сегмента FreeCache.
func (rt *FreeCacheDriver) CompareAndSwap(key, expected, value []byte, ttl int) (bool, error) {
	_, replaced, err := rt.ch.Update(key, func(current []byte, found bool) ([]byte, bool, int) {
		match := expected == nil && !found || expected != nil && found && bytes.Equal(current, expected)
		return value, match, ttl
	})
	return replaced && err == nil, err
}
