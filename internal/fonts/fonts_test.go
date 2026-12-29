package fonts

import (
	"sync"
	"testing"
)

// Opening a project starts several jobs that all need fonts at once. This used
// to crash the app now and then, because one could see a half-loaded list.
func TestManyAtOnce(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var wg sync.WaitGroup
	go1 := make(chan struct{})
	for range 64 {
		wg.Go(func() {
			<-go1
			if len(All()) == 0 || !Exists("sans") || Config() == "" {
				t.Error("fonts were not ready")
			}
		})
	}
	close(go1)
	wg.Wait()
}
