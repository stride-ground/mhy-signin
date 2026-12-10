package mhyproto

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
)

func md5hex(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

func DSAppOrWeb(timestamp, nonce, salt string) string {
	c := md5hex(fmt.Sprintf("salt=%s&t=%s&r=%s", salt, timestamp, nonce))
	return fmt.Sprintf("%s,%s,%s", timestamp, nonce, c)
}

func DSX6(timestamp, nonce, query, body, salt string) string {
	c := md5hex(fmt.Sprintf("salt=%s&t=%s&r=%s&b=%s&q=%s", salt, timestamp, nonce, body, query))
	return fmt.Sprintf("%s,%s,%s", timestamp, nonce, c)
}

func DSPassport(timestamp, nonce, body, salt string) string {
	c := md5hex(fmt.Sprintf("salt=%s&t=%s&r=%s&b=%s&q=", salt, timestamp, nonce, body))
	return fmt.Sprintf("%s,%s,%s", timestamp, nonce, c)
}
