// Package guid 封装密码学安全随机数
package guid

import (
	"crypto/rand"
	"encoding/binary"
	"sync"
)

// CryptoBufRand 批量缓冲密码学随机，替代sdrapkin/guid
type CryptoBufRand struct {
	mu  sync.Mutex
	buf [1024 * 8]byte // 预缓存1024个uint64(8KB)
	off int
}

var globalCryptoRand = &CryptoBufRand{}

// Next 返回密码学安全 uint64，并发安全；buffer耗尽才发起系统调用
func (r *CryptoBufRand) Next() (uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	// buffer不足8字节，重新填充
	if r.off+8 > len(r.buf) {
		_, err := rand.Read(r.buf[:])
		if err != nil {
			return 0, err
		}
		r.off = 0
	}

	val := binary.BigEndian.Uint64(r.buf[r.off:])
	r.off += 8
	return val, nil
}

func NextUint64() (uint64, error) {
	return globalCryptoRand.Next()
}

// Next 返回密码学安全 uint64；如果系统随机数不可用则 panic
// 用于生成数据库主键/会话ID等必须唯一的标识符
func Next() uint64 {
	val, err := globalCryptoRand.Next()
	if err != nil {
		panic("guid: crypto/rand.Read failed after retries: " + err.Error())
	}
	return val
}
