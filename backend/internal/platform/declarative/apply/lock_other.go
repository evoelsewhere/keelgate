//go:build !(linux || darwin || freebsd || netbsd || openbsd)

package apply

import (
	"os"
	"sync"
)

// Two writers of one registry run in containers, which are Linux. On other
// systems the file is only opened, and the runs of one process exclude each
// other, so two processes must not write one directory at the same time.
var processLocks sync.Map // path -> *sync.Mutex

func tryLock(f *os.File) (release func(), held bool, err error) {
	m, _ := processLocks.LoadOrStore(f.Name(), &sync.Mutex{})
	mu := m.(*sync.Mutex)
	if !mu.TryLock() {
		return nil, false, nil
	}
	return mu.Unlock, true, nil
}
