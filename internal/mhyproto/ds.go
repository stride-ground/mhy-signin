package mhyproto

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
)

const (
	SaltApp         = "9c7b896d7483e9070b27c55f1959c4d5"
	SaltWeb         = "4751cb5557bfad5e249e58462c39fb0a"
	SaltX6          = "t0qEgfub6cvueAPgR5m9aQWWVciEer7v"
	SaltPassport    = "JwYDpKvLj6MrMqqYU6jTKF17KNO2PXoS"
	AppVersion      = "2.117.0"
	PassportVersion = "2.44.0"
	AppID           = "bll8iq97cem8"
)

func md5hex(text string) string {
	sum := md5.Sum([]byte(text))
	return hex.EncodeToString(sum[:])
}

func DSAppOrWeb(timestamp, nonce string, web bool) string {
	salt := SaltApp
	if web {
		salt = SaltWeb
	}
	c := md5hex(fmt.Sprintf("salt=%s&t=%s&r=%s", salt, timestamp, nonce))
	return fmt.Sprintf("%s,%s,%s", timestamp, nonce, c)
}

func DSX6(timestamp, nonce, query, body string) string {
	c := md5hex(fmt.Sprintf("salt=%s&t=%s&r=%s&b=%s&q=%s", SaltX6, timestamp, nonce, body, query))
	return fmt.Sprintf("%s,%s,%s", timestamp, nonce, c)
}

func DSPassport(timestamp, nonce, body string) string {
	c := md5hex(fmt.Sprintf("salt=%s&t=%s&r=%s&b=%s&q=", SaltPassport, timestamp, nonce, body))
	return fmt.Sprintf("%s,%s,%s", timestamp, nonce, c)
}
