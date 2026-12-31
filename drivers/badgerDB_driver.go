package drivers

import (
	"bytes"
	"errors"
	"sync"
	"time"

	"github.com/dgraph-io/badger/v4"
)

// BadgerDBDriver зберігає записи кешу в Badger на диску.
type BadgerDBDriver struct {
	db        *badger.DB
	mu        sync.RWMutex // DropAll та Close потребують виключного доступу до БД.
	stop      chan struct{}
	done      chan struct{}
	closeOnce sync.Once
	closeErr  error
}

// NewBadgerDBDriver відкриває базу даних і запускає періодичне очищення журналу.
func NewBadgerDBDriver(dir string) (*BadgerDBDriver, error) {
	opts := badger.DefaultOptions(dir)

	db, err := badger.Open(opts)
	if err != nil {
		return nil, err
	}

	drv := &BadgerDBDriver{db: db, stop: make(chan struct{}), done: make(chan struct{})}

	// Одноразовий GC на старті — ігноруємо “no cleanup”.
	if err := runVlogGC(db, 0.5); err != nil {
		_ = db.Close()
		return nil, err
	}

	// Періодичний GC у фоні.
	go gcLoop(drv.stop, drv.done, 15*time.Minute, func() {
		drv.mu.RLock()
		defer drv.mu.RUnlock()
		_ = runVlogGC(db, 0.5)
	})

	return drv, nil
}

func gcLoop(stop <-chan struct{}, done chan<- struct{}, period time.Duration, run func()) {
	defer close(done)
	t := time.NewTicker(period)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			run()
		}
	}
}

func runVlogGC(db *badger.DB, discard float64) error {
	for {
		err := db.RunValueLogGC(discard)
		switch {
		case errors.Is(err, badger.ErrNoRewrite):
			return nil // нічого не зібрано — це OK
		case errors.Is(err, badger.ErrRejected):
			return nil // GC відхилено — теж не критично
		case err != nil:
			return err // інші помилки — повертаємо
		default:
			// Щось зібрали — пробуємо ще раз, поки не отримаємо ErrNoRewrite.
			continue
		}
	}
}

// Get повертає копію значення.
func (rt *BadgerDBDriver) Get(key []byte) (val []byte, exist bool, err error) {
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	if rt.db.IsClosed() {
		return nil, false, badger.ErrDBClosed
	}

	err = rt.db.View(func(txn *badger.Txn) error {
		item, e := txn.Get(key)
		if e != nil {
			if errors.Is(e, badger.ErrKeyNotFound) {
				return nil // не помилка: просто немає ключа
			}
			return e
		}
		exist = true
		return item.Value(func(v []byte) error {
			val = append(val[:0], v...) // копія значення
			return nil
		})
	})
	return
}

// Set записує значення та встановлює строк дії у секундах.
func (rt *BadgerDBDriver) Set(key, value []byte, expiriesSecond int) error {
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	if rt.db.IsClosed() {
		return badger.ErrDBClosed
	}

	return rt.db.Update(func(txn *badger.Txn) error {
		e := badger.NewEntry(key, value)
		if expiriesSecond > 0 {
			e = e.WithTTL(time.Duration(expiriesSecond) * time.Second)
		}
		return txn.SetEntry(e)
	})
}

// Del видаляє запис за ключем.
func (rt *BadgerDBDriver) Del(key []byte) error {
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	if rt.db.IsClosed() {
		return badger.ErrDBClosed
	}

	return rt.db.Update(func(txn *badger.Txn) error {
		err := txn.Delete(key)
		if errors.Is(err, badger.ErrKeyNotFound) {
			return nil
		}
		return err
	})
}

// Clear очікує завершення поточних операцій і видаляє всі записи.
func (rt *BadgerDBDriver) Clear() error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.db.IsClosed() {
		return badger.ErrDBClosed
	}

	return rt.db.DropAll()
}

// Close зупиняє очищення журналу, чекає на завершення операцій та закриває базу.
func (rt *BadgerDBDriver) Close() error {
	rt.closeOnce.Do(func() {
		close(rt.stop)
		<-rt.done
		rt.mu.Lock()
		defer rt.mu.Unlock()
		rt.closeErr = rt.db.Close()
	})
	return rt.closeErr
}

// CompareAndSwap звіряє поточне значення і записує нове в одній транзакції.
func (rt *BadgerDBDriver) CompareAndSwap(key, expected, value []byte, ttl int) (bool, error) {
	rt.mu.RLock()
	defer rt.mu.RUnlock()
	if rt.db.IsClosed() {
		return false, badger.ErrDBClosed
	}

	matched := false
	err := rt.db.Update(func(txn *badger.Txn) error {
		item, err := txn.Get(key)
		if errors.Is(err, badger.ErrKeyNotFound) {
			if expected != nil {
				return nil
			}
		} else if err != nil {
			return err
		} else {
			if expected == nil {
				return nil
			}
			err = item.Value(func(current []byte) error {
				matched = bytes.Equal(current, expected)
				return nil
			})
			if err != nil || !matched {
				return err
			}
		}
		matched = true
		entry := badger.NewEntry(key, value)
		if ttl > 0 {
			entry = entry.WithTTL(time.Duration(ttl) * time.Second)
		}
		return txn.SetEntry(entry)
	})
	if errors.Is(err, badger.ErrConflict) {
		return false, nil
	}
	return matched && err == nil, err
}
