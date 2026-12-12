package gates

import (
	"strings"
	"testing"
)

func TestPythonSelectors(t *testing.T) {
	source := []byte(`"""def test_in_docstring(): pass"""
async def test_real(): pass
def helper():
    def test_nested(): pass
class Utility:
    def test_helper(self): pass
class TestProbe:
    @fixture
    def test_bound(self): pass
    class TestChild:
        def test_hidden(self): pass
class Checks(
        Mixin,  # TestCase here is only a comment
        unittest.TestCase):
    async def test_method(self): pass
class Other(factory(TestCase)):
    def test_helper(self): pass
`)
	for _, name := range []string{"test_real", "TestProbe::test_bound", "Checks::test_method"} {
		if v, why := pythonDefinition("test.py", source, name); v != observed {
			t.Errorf("%s: %v %s", name, v, why)
		}
	}
	for _, name := range []string{"test_in_docstring", "test_nested", "Utility::test_helper", "test_bound", "TestChild::test_hidden", "Other::test_helper"} {
		if v, why := pythonDefinition("test.py", source, name); v != absent {
			t.Errorf("%s: %v %s", name, v, why)
		}
	}
	if v, why := pythonDefinition("test.py", []byte("def test_bad():\n  x = \n"), "test_bad"); v != absent || !strings.Contains(why, "does not parse") {
		t.Errorf("accepted a syntax error: %v %s", v, why)
	}
}
