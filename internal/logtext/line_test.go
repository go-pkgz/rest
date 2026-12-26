package logtext

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOneLine(t *testing.T) {
	assert.Equal(t, "a b c d e f g h", OneLine("a\nb\rc\vd\fe\u0085f\u2028g\u2029h"))
	assert.Equal(t, "a  b", OneLine("a\r\nb"), "a space for each character")
	assert.Equal(t, "a\tb  ю", OneLine("a\tb  ю"))
}
