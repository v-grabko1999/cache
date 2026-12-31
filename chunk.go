package cache

import (
	"crypto/rand"
	"errors"
	"sync"

	"github.com/vmihailenco/msgpack/v5"
)

var (
	// ErrChunkConflict означає зміну, видалення або завершення строку дії запису.
	// Відкрийте чанк заново та повторно застосуйте зміну.
	ErrChunkConflict = errors.New("конфлікт версії чанку: дані були змінені паралельно")
)

// Chunk зберігає в пам’яті знімок групи записів. Методи безпечно викликати
// одночасно. OnSet та OnSetRaw можуть виконати одну фабрику кілька разів.
// SaveChanges атомарно замінює запис, якщо він не змінився з часу читання.
type Chunk struct {
	ch             *Cache
	name           string
	expiriesSecond int

	mu         sync.Mutex
	memoryData ChunkRaw
	baseRaw    []byte // Точні початкові байти для CompareAndSwap.
	changes    bool
}

// ChunkRaw — серіалізований стан чанку.
// Version — номер версії у поточному поколінні.
// Generation відрізняє повторно створений чанк від видаленого чи простроченого.
// Data — key/value, де value зберігається як []byte.
type ChunkRaw struct {
	Version    uint64
	Generation [16]byte
	Data       map[string][]byte
}

// getChunkKey створює ключ для збереження payload чанку в кеші.
func getChunkKey(name string) []byte {
	return []byte("cache_package_chank_" + name)
}

// loadToMemory викликається лише під час створення Chunk.
func (ch *Chunk) loadToMemory() error {
	key := getChunkKey(ch.name)
	for {
		raw, exists, err := ch.ch.Get(key)
		if err != nil {
			return err
		}
		if exists {
			if err := msgpack.Unmarshal(raw, &ch.memoryData); err != nil {
				return err
			}
			ch.baseRaw = raw
			return nil
		}

		initial := ChunkRaw{Data: make(map[string][]byte)}
		if _, err := rand.Read(initial.Generation[:]); err != nil {
			return err
		}
		raw, err = msgpack.Marshal(initial)
		if err != nil {
			return err
		}
		swapped, err := ch.ch.dr.CompareAndSwap(key, nil, raw, ch.expiriesSecond)
		if err != nil {
			return err
		}
		if swapped {
			ch.memoryData = initial
			ch.baseRaw = raw
			return nil
		}
		// Інший виклик міг створити запис між читанням та спробою запису.
	}
}

// Set кодує val у msgpack та зберігає результат у RAM-снапшоті.
// Значення в RAM зберігається як копія []byte (див. SetRaw).
func (ch *Chunk) Set(key []byte, val any) error {
	b, err := msgpack.Marshal(val)
	if err != nil {
		return err
	}
	ch.SetRaw(key, b)
	return nil
}

// Get читає []byte з RAM-снапшота та декодує msgpack у dst (dst має бути вказівником).
// Повертає exist=false, якщо ключ відсутній.
func (ch *Chunk) Get(key []byte, dst any) (exist bool, err error) {
	raw, exist := ch.GetRaw(key)
	if !exist {
		return false, nil
	}
	if err := msgpack.Unmarshal(raw, dst); err != nil {
		return true, err
	}
	return true, nil
}

// OnSetCh — фабрика значення для OnSet.
// Викликається лише якщо ключ відсутній у RAM-снапшоті.
type OnSetCh func() (value any, err error)

// OnSet заповнює dst даними з ключа, а якщо ключ відсутній — генерує значення через fn,
// кодує його у msgpack, зберігає у RAM через SetRaw і декодує у dst.
//
// На відміну від OnSetRaw, цей метод працює з типізованими значеннями (any <-> msgpack).
// Метод не викликає SaveChanges(): коміт залишається відповідальністю викликача.
func (ch *Chunk) OnSet(key []byte, dst any, fn OnSetCh) error {
	// 1) швидкий шлях: спробувати прочитати з RAM
	if ok, err := ch.Get(key, dst); err != nil {
		return err
	} else if ok {
		return nil
	}

	// 2) якщо немає — генеруємо значення
	v, err := fn()
	if err != nil {
		return err
	}

	// 3) кодуємо та кладемо в RAM
	b, err := msgpack.Marshal(v)
	if err != nil {
		return err
	}

	ch.SetRaw(key, b)

	// 4) декодуємо назад у dst (щоб dst гарантовано заповнився даними саме з кодека)
	if err := msgpack.Unmarshal(b, dst); err != nil {
		return err
	}

	return nil
}

// GetRaw повертає значення з RAM-снапшота по ключу.
// Повертає копію []byte, щоб викликач не міг мутувати внутрішній стан чанку.
func (ch *Chunk) GetRaw(key []byte) (val []byte, exist bool) {
	ch.mu.Lock()
	defer ch.mu.Unlock()

	if ch.memoryData.Data == nil {
		return nil, false
	}

	v, ok := ch.memoryData.Data[string(key)]
	if !ok {
		return nil, false
	}

	valCopy := make([]byte, len(v))
	copy(valCopy, v)
	return valCopy, true
}

// GetAndDelRaw повертає значення з RAM-снапшота та видаляє ключ.
// Повертає копію []byte і встановлює changes=true.
func (ch *Chunk) GetAndDelRaw(key []byte) (val []byte, exist bool, err error) {
	ch.mu.Lock()
	defer ch.mu.Unlock()

	if ch.memoryData.Data == nil {
		return nil, false, nil
	}

	v, ok := ch.memoryData.Data[string(key)]
	if !ok {
		return nil, false, nil
	}

	valCopy := make([]byte, len(v))
	copy(valCopy, v)

	delete(ch.memoryData.Data, string(key))
	ch.changes = true

	return valCopy, true, nil
}

// SetRaw записує значення у RAM-снапшот по ключу.
// Значення копіюється, щоб викликач не міг змінити байти “постфактум” через aliasing.
func (ch *Chunk) SetRaw(key, val []byte) {
	ch.mu.Lock()
	defer ch.mu.Unlock()

	if ch.memoryData.Data == nil {
		ch.memoryData.Data = make(map[string][]byte)
	}

	valCopy := make([]byte, len(val))
	copy(valCopy, val)
	ch.memoryData.Data[string(key)] = valCopy
	ch.changes = true
}

// Del видаляє ключ з RAM-снапшота і встановлює changes=true.
func (ch *Chunk) Del(key []byte) {
	ch.mu.Lock()
	defer ch.mu.Unlock()

	if ch.memoryData.Data == nil {
		return
	}

	delete(ch.memoryData.Data, string(key))
	ch.changes = true
}

// Clear очищає RAM-снапшот (видаляє всі ключі) і встановлює changes=true.
func (ch *Chunk) Clear() {
	ch.mu.Lock()
	defer ch.mu.Unlock()

	ch.memoryData.Data = make(map[string][]byte)
	ch.changes = true
}

// OnSetRaw виконує fn і записує результат у RAM (SetRaw), якщо ключ відсутній.
// Повертає []byte (копію) так само, як GetRaw.
//
// Увага: цей метод працює з “сирими” байтами. Якщо ви використовуєте типізовані значення,
// використовуйте OnSet + Set/Get (msgpack).
func (ch *Chunk) OnSetRaw(key []byte, fn OnSet) (val []byte, err error) {
	val, exist := ch.GetRaw(key)
	if exist {
		return val, nil
	}

	val, err = fn()
	if err != nil {
		return nil, err
	}

	ch.SetRaw(key, val)
	return val, nil
}

// SaveChanges зберігає зміни одним атомарним записом. У разі
// ErrChunkConflict відкрийте чанк заново та повторно застосуйте свої зміни.
func (ch *Chunk) SaveChanges() error {
	ch.mu.Lock()
	defer ch.mu.Unlock()
	if !ch.changes {
		return nil
	}
	next := ch.memoryData
	next.Version++
	raw, err := msgpack.Marshal(next)
	if err != nil {
		return err
	}
	swapped, err := ch.ch.dr.CompareAndSwap(getChunkKey(ch.name), ch.baseRaw, raw, ch.expiriesSecond)
	if err != nil {
		return err
	}
	if !swapped {
		return ErrChunkConflict
	}
	ch.memoryData.Version = next.Version
	ch.baseRaw = raw
	ch.changes = false
	return nil
}
