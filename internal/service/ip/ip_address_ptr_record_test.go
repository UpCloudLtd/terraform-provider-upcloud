package ip

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDefaultPTRRecord(t *testing.T) {
	for address, expected := range map[string]string{
		"185.70.197.194": "185-70-197-194.pl-waw1.upcloud.host",
		"2a04:3544:8000:1000:e0a4:b3ff:fe19:512f": "e0a4-b3ff-fe19-512f.v6.pl-waw1.upcloud.host",
		"2a04:3544:8000:1000:e0a4:b3ff:fe19:07bf": "e0a4-b3ff-fe19-07bf.v6.pl-waw1.upcloud.host",
		"2a04:3544:8000:1000::1":                  "0000-0000-0000-0001.v6.pl-waw1.upcloud.host",
	} {
		actual, err := defaultPTRRecord(address, "pl-waw1")
		assert.NoError(t, err)
		assert.Equal(t, expected, actual)
	}

	_, err := defaultPTRRecord("185.70.197.194", "")
	assert.Error(t, err)
}
