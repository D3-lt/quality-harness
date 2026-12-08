import pytest


def test_top_one():
    """doc"""
    x = 1
    # trailing comment inside body


class TestKlass:
    def test_method(self):
        s = """
def test_in_string():
    pass
"""
        return s

    @pytest.mark.parametrize("a", [
        1,
        2,
    ])
    def test_decorated(self, a):
        assert a

    async def test_async_method(self):
        pass

    def helper(self): return 1

    def test_late(self):
        return 'method'


def test_after_class(): pass


def test_late():
    return 'top'


if True:
    def test_in_if():
        pass
else:
    def test_in_else():
        pass

if False:
    pass
elif True:
    def test_in_elif():
        pass
else:
    def test_in_elif_else():
        pass

try:
    import foo
except ImportError:
    def test_in_except(): pass
else:
    def test_in_try_else():
        pass
finally:
    def test_in_finally():
        pass

for _ in range(1):
    def test_in_for():
        pass
else:
    def test_in_for_else():
        pass

with open("f") as fh:
    def test_in_with():
        pass


def test_outer():
    def test_inner():
        return 1

    def helper_inner():
        return 2
    return test_inner


def test_dup():
    return 1


class Other:
    def test_dup(self):
        return 2


def test_multiline_sig(
    a,
    b=1,
):
    return (a +
            b)


def testing_helper():
    x = [1,
2,
3]
    return x


def test_cont():
    y = 1 + \
        2
    return y


async def test_async_top():
    await x


match 1:
    case 1:
        def test_in_case():
            pass


class Deep:
    if True:
        def test_deep_if(self):
            pass

    def test_deep_direct(self):
        pass


@pytest.mark.skip
@pytest.mark.parametrize("a", [1,
                               2])
def test_two_decorators(a):
    return a


def test_no_body_end(): pass


def test_semicolons(): a = 1; b = 2


def test_str_end():
    return '''x
y'''


def TestNotLower():
    pass


def test_last():
    return 1
