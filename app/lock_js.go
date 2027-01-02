package app

import "syscall/js"

// lockFile locks the file name among the tabs of the browser and returns how to
// unlock it. The page then has the file as the last tab has stored it, see
// lockStored in web/editor/worker.js. Without that function, in tests for
// example, there is nothing to lock.
func lockFile(name string) (func(), error) {
	lock := js.Global().Get("lockStored")
	if lock.Type() != js.TypeFunction {
		return func() {}, nil
	}
	answer := make(chan js.Value, 1)
	var done js.Func
	done = js.FuncOf(func(_ js.Value, args []js.Value) any {
		done.Release()
		answer <- args[0]
		return nil
	})
	lock.Invoke(name, lockWait.Milliseconds(), done)
	unlock := <-answer
	if unlock.Type() != js.TypeFunction {
		return nil, errLocked
	}
	return func() { unlock.Invoke() }, nil
}

// tryLockFile locks nothing. Only drafts need it, and the browser keeps none,
// see Server.Recent.
func tryLockFile(string) (func(), error) { return func() {}, nil }
