// Package drivers містить реалізації cache.CacheDriver для FreeCache і Badger.
//
// Для кешу в оперативній пам’яті передайте готовий екземпляр FreeCache.
//
//	driver := drivers.NewFreeCacheDriver(freecache.NewCache(16 << 20))
//	c := cache.NewCache(driver)
//	defer c.Close()
//
// Щоб зберігати записи на диску між запусками, відкрийте каталог Badger.
//
//	driver, err := drivers.NewBadgerDBDriver("./var/cache")
//	if err != nil {
//		return err
//	}
//	c := cache.NewCache(driver)
//	defer c.Close()
//
// Перед закриттям бази Badger драйвер зупиняє фонове очищення журналу
// та очікує на завершення поточних операцій.
package drivers
