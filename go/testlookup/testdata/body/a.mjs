import test from 'node:test';
// test('commented out', () => { assert(0) });
test('plain', () => { assert.equal(1, 1); });
test("regex quote", () => { const r = /"/; assert.match('"', r); });
test('template ${x}', () => {});
test(`tpl`, () => { const s = `a ${ `nested // not a comment` } b`; assert.ok(s); });
test('arrow expr', () => assert.ok(1));
test('options', { skip: false }, () => { expect(2).toBe(2); });
test('crlf\r\nname', () => {});
describe('suite', () => { it('inner', () => { helperCheck(); }); });
function helperCheck() { assert.ok(true); }
test('calls only', () => { run(); });
test('division', () => { const a = 8 / 2 / 2; assert.equal(a, 2); });
test('string with // slashes', () => { assert.equal('//', '//'); });
test('unicode é', () => { assert.equal('é', 'é'); });
test('later', () => {
  // comment
  assert.ok(1)   ;
});
