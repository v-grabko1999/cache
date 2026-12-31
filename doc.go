// Package cache надає кеш зі строком дії та типізовані групи записів поверх
// CacheDriver.
//
// Передайте драйвер у NewCache і закрийте кеш, коли завершите роботу.
//
//	driver := drivers.NewFreeCacheDriver(freecache.NewCache(16 << 20))
//	c := cache.NewCache(driver)
//	defer c.Close()
//
//	if err := c.Set([]byte("session"), payload, 60); err != nil {
//		return err
//	}
//	payload, exists, err := c.Get([]byte("session"))
//
// FreeCache і Badger приймають строк дії в секундах. Нуль вимикає обмеження часу.
//
// # Групи записів
//
// Chunk завантажує знімок групи записів у пам’ять. Set, Del і Clear змінюють
// цей знімок. Щоб записати зміни, викличте SaveChanges.
//
//	chunk, err := c.Chunk("settings", 300)
//	if err != nil {
//		return err
//	}
//	if err := chunk.Set([]byte("profile"), profile); err != nil {
//		return err
//	}
//	if err := chunk.SaveChanges(); err != nil {
//		return err
//	}
//
// Якщо SaveChanges повертає ErrChunkConflict, викликач має відкрити Chunk заново,
// повторно застосувати свою зміну й зберегти її. Видалення чи завершення строку
// дії також спричиняє конфлікт під час запису застарілого знімка. Дані й версія
// зберігаються разом і замінюються однією атомарною операцією драйвера.
package cache
