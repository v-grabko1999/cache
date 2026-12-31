package cache

// CacheDriver зберігає послідовності байтів за ключем. Строк дії задається
// в секундах. Нуль означає запис без обмеження часу.
type CacheDriver interface {
	// Get повертає незалежну копію значення. Якщо ключа немає, exist=false і err=nil.
	Get(key []byte) (val []byte, exist bool, err error)
	Set(key, val []byte, expiriesSecond int) error

	// CompareAndSwap атомарно створює запис за відсутнім ключем, коли
	// expected == nil, або замінює наявне значення, що побайтово дорівнює
	// expected. У разі конфлікту повертає false і nil.
	CompareAndSwap(key, expected, value []byte, expiriesSecond int) (bool, error)

	Del(key []byte) error
	Clear() error
	Close() error
}
