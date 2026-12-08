import fc from 'fast-check';
import { describe, expect, test } from 'vitest';
import { emojiFirstUnits, emojiRegex } from '../src/emoji-regex.gen.js';
import { DEFAULT_NEST_LIMIT, lineEndFrom, mergeText, newState, plainRunChars, plainRunEnd, plainRuns, searchGuard } from '../src/internal/parser.js';
import type { State } from '../src/internal/parser.js';
import { codeUnits, fragments, prng, stressUnits } from './helpers.js';
import { fixtureNames, loadFixture } from './fixtures.js';

interface RunResult { tree: string; work: number }

/**
 * Parses input with plain runs on or off and returns the result and the number
 * of nodes the top-level loop read before merging the text. Limits that are
 * given replace the work budget and the memo storage bound.
 */
function parseForRuns(input: string, simple: boolean, nestLimit: number, runs: boolean, workLimit?: number, memLimit?: number): [RunResult, number] {
	// 地の文のまとめ読みと検索の前判定を一緒に切り替える
	const saved = [plainRuns.enabled, searchGuard.enabled];
	plainRuns.enabled = runs;
	searchGuard.enabled = runs;
	try {
		const state = newState(input, simple, nestLimit);
		if (workLimit !== undefined) state.budget.limit = workLimit;
		if (memLimit !== undefined) state.budget.memLimit = memLimit;
		const nodes = state.parseNodes(false);
		return [{ tree: JSON.stringify(mergeText(nodes)), work: state.budget.used }, nodes.length];
	} finally {
		[plainRuns.enabled, searchGuard.enabled] = saved;
	}
}

// Go版のrunFragmentsと同じ考え方: 構文の開き・閉じ・区切りと、plainRunEndが止まる文字の前後
const runFragments: readonly string[] = [
	...fragments,
	'abc', 'xyz', 'h', 'ht', 'ttp', '?', '2', '9', '0', '1⃣', '1️', '⃣', '♾️', '♾', '®', '‼', '〰', '日本語', 'ｱ',
	'1a', 'a1', '"', '+', '|', '𠀀',
	'[search]', 'SEARCH', 'Search', ' [search]', ' [検索]', '\u3000検索', '\tsearch', ' 検索\n', ' search\r\n', '検索 検索', '[検索',
];

function corpus(): string[] {
	const seen = new Set<string>();
	for (const name of fixtureNames()) {
		for (const c of loadFixture(name).cases) seen.add(c.input);
	}
	for (const unit of Object.values(stressUnits)) {
		seen.add(unit.repeat(40));
		seen.add(('ab ' + unit + ' cd').repeat(20));
	}
	const next = prng(4378);
	for (let i = 0; i < 30000; i++) {
		const n = 1 + Math.floor(next() * 30);
		let s = '';
		for (let j = 0; j < n; j++) s += runFragments[Math.floor(next() * runFragments.length)];
		seen.add(s);
	}
	return [...seen];
}

const inputs = corpus();

describe('plain runs', () => {
	test('give the same tree and work as reading one character at a time', () => {
		expect(inputs.length).toBeGreaterThan(40000);
		let merged = 0;
		for (const input of inputs) {
			for (const [simple, limit] of [[false, DEFAULT_NEST_LIMIT], [false, 0], [false, 1], [false, 2], [false, 5], [true, DEFAULT_NEST_LIMIT]] as const) {
				const [on, onNodes] = parseForRuns(input, simple, limit, true);
				const [off, offNodes] = parseForRuns(input, simple, limit, false);
				if (on.tree !== off.tree || on.work !== off.work) {
					expect(on, `simple=${simple} nestLimit=${limit} input=${JSON.stringify(input)}`).toStrictEqual(off);
				}
				// 最上位のノードが減ったなら、どこかで地の文をまとめて読んだ
				if (!simple && limit === DEFAULT_NEST_LIMIT && onNodes < offNodes) merged++;
			}
		}
		// 何も伸ばさずに比べても一致してしまうので、実際にまとめて読んだ入力が十分あることを見る
		expect(merged).toBeGreaterThan(10000);
	}, 300_000);

	test('give the same tree and work when the work budget runs out', () => {
		let compared = 0;
		for (let i = 0; i < inputs.length; i += 7) {
			const input = inputs[i];
			for (const simple of [false, true]) {
				const full = parseForRuns(input, simple, DEFAULT_NEST_LIMIT, false)[0].work;
				if (full < 4) continue;
				for (const limit of [0, 1, Math.floor(full / 3), Math.floor(full / 2), full - 1 - (i % 3)]) {
					const [on] = parseForRuns(input, simple, DEFAULT_NEST_LIMIT, true, limit);
					const [off] = parseForRuns(input, simple, DEFAULT_NEST_LIMIT, false, limit);
					if (on.tree !== off.tree || on.work !== off.work) {
						expect(on, `simple=${simple} limit=${limit} input=${JSON.stringify(input)}`).toStrictEqual(off);
					}
					compared++;
				}
			}
		}
		expect(compared).toBeGreaterThan(20000);
	}, 300_000);

	test('give the same tree and work when the memo storage runs out', () => {
		// メモの上限に届くと、そこで仕事量の上限も使い切った扱いになる
		let reached = 0;
		for (const unit of Object.values(stressUnits)) {
			for (const input of [unit.repeat(300), ('ab ' + unit + ' cd').repeat(150)]) {
				for (const memLimit of [1 << 10, 8 << 10, 64 << 10]) {
					const [on, onNodes] = parseForRuns(input, false, DEFAULT_NEST_LIMIT, true, undefined, memLimit);
					const [off, offNodes] = parseForRuns(input, false, DEFAULT_NEST_LIMIT, false, undefined, memLimit);
					expect(on, `memLimit=${memLimit} input=${JSON.stringify(input)}`).toStrictEqual(off);
					// メモの上限で打ち切られ、その前に地の文をまとめて読んでいた場合を数える
					const state = newState(input, false, DEFAULT_NEST_LIMIT);
					state.budget.memLimit = memLimit;
					state.parseNodes(false);
					if (state.budget.used > state.budget.limit && state.budget.memUsed > memLimit / 2 && onNodes < offNodes) reached++;
				}
			}
		}
		// 上限に届かないまま比べても意味が無いので、届いた入力が十分あることを見る
		expect(reached).toBeGreaterThan(20);
	});

	test('give the same tree and work on arbitrary code units', () => {
		// 対でないサロゲートを含む入力でも、まとめ方で結果が変わらない
		fc.assert(fc.property(codeUnits, (input) => {
			for (const simple of [false, true]) {
				expect(parseForRuns(input, simple, DEFAULT_NEST_LIMIT, true)[0]).toStrictEqual(parseForRuns(input, simple, DEFAULT_NEST_LIMIT, false)[0]);
			}
		}), { numRuns: 3000 });
	});
});

describe('plainRunEnd', () => {
	test.each([
		['', 0, 0],
		['abc', 3, 3],
		['日本語', 3, 3],
		['ab cd', 5, 5],
		['a\nb', 1, 1],
		['a\rb', 1, 1],
		['ab<b>', 2, 2],
		['ab*', 2, 2],
		['ab_', 2, 2],
		['ab`', 2, 2],
		['ab\\', 2, 2],
		['ab~', 2, 2],
		['ab$', 2, 2],
		['ab@', 2, 2],
		['ab#', 2, 2],
		['ab:', 2, 2],
		['ab[', 2, 2],
		// 中身の閉じや引用の印では止めない(まとめるのは最上位の行の途中だけ)
		['ab]', 3, 3],
		['ab(', 3, 3],
		['ab)', 3, 3],
		['ab>', 3, 3],
		// URLの始まりになり得るhだけで止める
		['ahttp', 1, 1],
		['ahb', 3, 3],
		['ah', 2, 2],
		// ?[だけで止める
		['a?[', 1, 1],
		['a?b', 3, 3],
		['a?', 2, 2],
		// keycapになり得る数字だけで止める
		['a1️⃣', 1, 1],
		['a1⃣', 1, 1],
		['a12', 3, 3],
		['a1', 2, 2],
		// 絵文字の先頭になり得る文字で止める
		['a😀', 1, 1],
		['a©', 1, 1],
		['a♾', 1, 1],
		['aあ', 2, 2],
		// コードポイントで数える
		['a𠀀b', 4, 3],
		['a\ud840b', 3, 3],
		['a\udc00b', 3, 3],
	])('%j ends at %i after %i code points', (input, end, chars) => {
		expect(plainRunEnd(input, 0)).toBe(end);
		expect(plainRunChars).toBe(chars);
	});

	test('starts anywhere', () => {
		expect(plainRunEnd('xx<abc*', 3)).toBe(6);
		expect(plainRunChars).toBe(3);
	});
});

describe('consumeText', () => {
	/** Calls parseOne once on a fresh state and returns the text it read. */
	function one(input: string, simple = false, setup: (s: State) => void = () => {}): string {
		const s = newState(input, simple, DEFAULT_NEST_LIMIT);
		setup(s);
		const n = s.parseOne();
		if (n?.type !== 'text') throw new Error(JSON.stringify(n));
		return n.props.text;
	}

	test('reads a run at the top level and in the simple parser', () => {
		expect(one('<abc*d')).toBe('<abc');
		expect(one('abc:d', true)).toBe('abc');
	});

	test('does not read past a newline nor inside a construct', () => {
		expect(one('\nabc')).toBe('\n');
		// 装飾の中(深さ1以上)とリンクのラベルの中は1文字ずつ
		expect(one('abc', false, (s) => { s.depth = 1; })).toBe('a');
		expect(one('abc', false, (s) => { s.inLink = true; })).toBe('a');
	});
});

test('an ASCII digit starts an emoji only before U+FE0F or U+20E3', () => {
	const re = new RegExp(emojiRegex.source, 'y');
	for (let d = 0x30; d <= 0x39; d++) {
		const digit = String.fromCharCode(d);
		// BMPと絵文字の面(U+1xxxx)は全部、残りの面は間引いて見る(Go版のテストは全部を見る)
		for (let cp = 0; cp <= 0x10ffff; cp += cp < 0x20000 ? 1 : 97) {
			if (cp >= 0xd800 && cp <= 0xdfff) continue;
			if (cp === 0xfe0f || cp === 0x20e3) continue;
			re.lastIndex = 0;
			// 3文字目には、keycapの並びを続けるどの文字が来てもよいようU+20E3を置く
			if (re.test(digit + String.fromCodePoint(cp) + '⃣')) {
				throw new Error(`${digit} U+${cp.toString(16)} starts an emoji`);
			}
		}
		re.lastIndex = 0;
		expect(re.test(digit + '️⃣')).toBe(true);
		re.lastIndex = 0;
		expect(re.test(digit + '⃣')).toBe(true);
	}
});

test('the ASCII emoji starters are #, * and the digits', () => {
	// plainRunEndのASCIIの分岐はemojiFirstを見ないので、その前提を固定する
	const ascii: number[] = [];
	for (let i = 0; i + 1 < emojiFirstUnits.length; i += 2) {
		for (let u = emojiFirstUnits[i]; u <= emojiFirstUnits[i + 1] && u < 0x80; u++) ascii.push(u);
	}
	expect(String.fromCharCode(...ascii)).toBe('#*0123456789');
	expect(plainRunEnd('a#', 0)).toBe(1);
	expect(plainRunEnd('a*', 0)).toBe(1);
});

describe('the line-end check of trySearch', () => {
	test.each([
		['a 検索', true],
		['a search', true],
		['a SEARCH', true],
		['a [検索]', true],
		['a [Search]', true],
		['a\u3000検索', true],
		['a\tsearch', true],
		['ab 検索', true],
		['a 検索 ', false],
		['a 検索x', false],
		['a検索', false],
		[' 検索', false],
		['検索', false],
		['a [検索', false],
		['a 検索]', false],
		['a 検索\nb', true],
		['a b\nc 検索', false],
		['a b\rc 検索', false],
		['aaaaaaaaaaaa', false],
	])('%j: %s', (input, want) => {
		const s = newState(input, false, DEFAULT_NEST_LIMIT);
		expect(s.searchMayEndAt(0, lineEndFrom(input, 0))).toBe(want);
	});

	test('lineEndFrom stops at the first CR or LF', () => {
		expect(lineEndFrom('ab\ncd', 0)).toBe(2);
		expect(lineEndFrom('ab\rcd\n', 0)).toBe(2);
		expect(lineEndFrom('ab\r\ncd', 0)).toBe(2);
		expect(lineEndFrom('abcd', 1)).toBe(4);
		expect(lineEndFrom('a\nb\nc', 2)).toBe(3);
	});
});
