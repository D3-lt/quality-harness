package hostile

import "testing"

// func TestInComment(t *testing.T) {
/* func TestInBlock(t *testing.T) {} */
var s = "func TestInString(t *testing.T) {"
var raw = `
func TestInRaw(t *testing.T) {
`

func TestReal(t *testing.T) {
	t.Run("sub one", func(t *testing.T) {})
	t.Run(`raw sub`, func(t *testing.T) {})
	t.Run('x', nil)
	// t.Run("commented", nil)
	xt.Run("prefixed", nil)
	ét.Run("unicode prefix", nil)
	t.Run( "spaced" ,nil)
	t.Run("mismatch', nil)
	t.Run("sub one", nil)
	t.Run("two words" , nil)
	t.Run("", nil)
	t.Run(name, nil)
}

func TestReal(t *testing.T) {}
func Test_underscore(t *testing.T) {}
func Testlower(t *testing.T) {}
func TestÜber(t *testing.T) {}
func Test٣(t *testing.T) {}
func Test (t *testing.T) {}
func Test(t *testing.T) {}
func FuzzThing(f *testing.F) {}
func Fuzzy(f *testing.F) {}
func (s *Suite) TestMethod(t *testing.T) {}
func (s Suite) TestReal(t *testing.T) {}
func (s Suite) Testlower(t *testing.T) {}
func (s *Suite) Test_m (t *testing.T) {}
	func TestIndented(t *testing.T) {}
func  TestTwoSpaces(t *testing.T) {}
func TestA1(t *testing.T) {}
func TestWithGeneric[T any](t *testing.T) {}
/* block
func TestInBlockMulti(t *testing.T) {}
*/ func TestAfterBlock(t *testing.T) {}
x := `back` func TestAfterRaw(t *testing.T) {}
