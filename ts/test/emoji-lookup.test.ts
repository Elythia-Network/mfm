import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, test } from 'vitest';
import { parse, parseSimple } from '../src/index.js';
import type { FixtureCase } from './fixtures.js';
import { testdataDir } from './fixtures.js';

const file = JSON.parse(readFileSync(join(testdataDir, 'emoji', 'lookup.json'), 'utf8')) as { known: string[]; cases: FixtureCase[] };
const hasEmoji = (name: string) => file.known.includes(name);

describe('hasEmoji', () => {
	test('has the shared cases', () => {
		expect(file.cases.length).toBeGreaterThanOrEqual(60);
	});

	test.each(file.cases)('$name', ({ input, options, output }) => {
		expect((options.parser === 'simple' ? parseSimple : parse)(input, { hasEmoji })).toEqual(output);
	});

	test('changes nothing when it is not given or knows no name', () => {
		for (const input of [':blob:abc', '> :blob:1\n**:a:b**', ':blob: x', '12:34:56', '']) {
			for (const p of [parse, parseSimple]) {
				expect(p(input, { hasEmoji: () => false })).toEqual(p(input));
				expect(p(input, { hasEmoji: undefined })).toEqual(p(input));
			}
		}
	});

	test('takes null like an option that is not given', () => {
		expect(parse(':blob:a', { hasEmoji: null as unknown as undefined })).toEqual(parse(':blob:a'));
		expect(parseSimple(':blob:a', null as unknown as undefined)).toEqual(parseSimple(':blob:a'));
	});

	test('does not pass the state of the parser as this', () => {
		const seen: unknown[] = [];
		parse(':blob:a', { hasEmoji(this: unknown) { seen.push(this); return true; } });
		expect(seen).toEqual([undefined]);
	});
});
