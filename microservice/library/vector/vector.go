package vector

import "sync"

type Service struct {
	Store Store
}

var once sync.Once
var BaseVector *Service

func InitWithVectorStore(store Store) {
	once.Do(func() {
		BaseVector = &Service{
			Store: store,
		}
	})
}
