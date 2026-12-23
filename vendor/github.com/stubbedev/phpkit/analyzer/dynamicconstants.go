package analyzer

import (
	"slices"
	"strings"
)

const (
	classMemcached = "Memcached"

	memcachedHaveEncoding = "HAVE_ENCODING"
	memcachedHaveIgbinary = "HAVE_IGBINARY"
	memcachedHaveJSON     = "HAVE_JSON"
	memcachedHaveMsgpack  = "HAVE_MSGPACK"
	memcachedHaveSASL     = "HAVE_SASL"
	memcachedHaveSession  = "HAVE_SESSION"
)

var memcachedDynamicConstants = []string{
	memcachedHaveEncoding, memcachedHaveIgbinary, memcachedHaveJSON, memcachedHaveMsgpack, memcachedHaveSASL, memcachedHaveSession,
}

func dynamicClassConstant(class, name string) bool {
	return strings.EqualFold(class, classMemcached) && slices.Contains(memcachedDynamicConstants, name)
}
