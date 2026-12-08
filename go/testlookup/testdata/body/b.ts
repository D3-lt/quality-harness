import { it, expect } from 'vitest';
it('generic <T>', () => { const f = <T,>(x: T) => x; expect(f(1)).toBe(1); });
it('nonnull', () => { const n = a!; expect(n / 2).toBe(1); });
it('type args', () => { const t = f<number> / 3; expect(t).toBe(0); });
