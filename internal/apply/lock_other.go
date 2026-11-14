//go:build !unix

package apply

// acquireLock 在非 Unix 平台（仅用于开发机测试）不做加锁。
func acquireLock(string) (func(), error) {
	return func() {}, nil
}
