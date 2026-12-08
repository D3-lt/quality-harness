<?php
class FooTest extends TestCase
{
    public function testOne()
    {
        $this->assertTrue(true); // c
        $s = <<<EOT
}
EOT;
    }

    #[Test]
    public function other(): void
    {
        $this->assertSame('a', "b $c");
    }

    /**
     * @test
     */
    public function docblock()
    {
        # hash comment
        $this->assertTrue(1);
    }
}
test('pest name', function () { expect(1)->toBe(1); });
it('pest fn', fn () => expect(2)->toBe(2));
