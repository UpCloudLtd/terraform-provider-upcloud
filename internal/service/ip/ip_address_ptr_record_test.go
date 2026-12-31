package ip

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDefaultPTRRecord(t *testing.T) {
	for address, expected := range map[string]string{
		"192.0.2.10":                             "192-0-2-10.pl-waw1.upcloud.host",
		"2001:db8:8000:1000:d4a0:b1ff:fe0c:1234": "d4a0-b1ff-fe0c-1234.v6.pl-waw1.upcloud.host",
		"2001:db8:8000:1000:d4a0:b1ff:fe0c:07bf": "d4a0-b1ff-fe0c-07bf.v6.pl-waw1.upcloud.host",
		"2001:db8:8000:1000::1":                  "0000-0000-0000-0001.v6.pl-waw1.upcloud.host",
	} {
		actual, err := defaultPTRRecord(address, "pl-waw1")
		assert.NoError(t, err)
		assert.Equal(t, expected, actual)
	}

	_, err := defaultPTRRecord("192.0.2.10", "")
	assert.Error(t, err)
}
