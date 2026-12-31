package cache

// NewCache створює кеш із драйвером dr. Після роботи викличте Close.
func NewCache(dr CacheDriver) *Cache {
	return &Cache{dr: dr}
}

// Cache зберігає записи за ключем і підтримує іменовані групи записів.
type Cache struct {
	dr CacheDriver
}

// Get повертає копію значення й ознаку наявності ключа.
func (ch *Cache) Get(key []byte) (val []byte, exist bool, err error) {
	return ch.dr.Get(key)
}

// GetAndDel читає наявний запис і видаляє його окремою операцією.
// Якщо видалення не вдалося, повертає прочитане значення, exist=true і помилку.
func (ch *Cache) GetAndDel(key []byte) (val []byte, exist bool, err error) {
	val, exist, err = ch.Get(key)
	if err != nil {
		return
	}

	if exist {
		err = ch.Del(key)
	}
	return
}

// Set записує значення зі строком дії в секундах. Нуль вимикає обмеження часу.
func (ch *Cache) Set(key, val []byte, expiriesSecond int) error {
	return ch.dr.Set(key, val, expiriesSecond)
}

// OnSet обчислює значення для відсутнього ключа.
type OnSet func() (value []byte, err error)

// OnSet повертає наявне значення або обчислює й записує його за допомогою fn.
// При паралельних викликах fn може виконатися кілька разів.
func (ch *Cache) OnSet(key []byte, fn OnSet, expiriesSecond int) (val []byte, err error) {
	val, exist, err := ch.Get(key)
	if err != nil {
		return
	}
	if !exist {
		val, err = fn()
		if err != nil {
			return
		}
		err = ch.Set(key, val, expiriesSecond)
	}
	return
}

// Del видаляє запис за ключем. Штатні драйвери допускають відсутність запису.
func (ch *Cache) Del(key []byte) error {
	return ch.dr.Del(key)
}

// Clear очищає сховище поточного драйвера.
func (ch *Cache) Clear() error {
	return ch.dr.Clear()
}

// Chunk відкриває іменовану групу записів або створює її за відсутності.
// Для збереження змін викличте Chunk.SaveChanges.
func (ch *Cache) Chunk(name string, expiriesSecond int) (*Chunk, error) {
	chunk := &Chunk{
		ch:             ch,
		name:           name,
		expiriesSecond: expiriesSecond,
	}

	if err := chunk.loadToMemory(); err != nil {
		return nil, err
	}

	return chunk, nil
}

// DeleteChunk видаляє групу записів зі сховища.
func (ch *Cache) DeleteChunk(name string) error {
	return ch.Del(getChunkKey(name))
}

// Close завершує роботу драйвера.
func (ch *Cache) Close() error {
	return ch.dr.Close()
}
