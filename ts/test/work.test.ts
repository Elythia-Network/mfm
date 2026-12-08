import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, test } from 'vitest';
import type { MfmNode } from '../src/index.js';
import { DEFAULT_NEST_LIMIT, newState } from '../src/internal/parser.js';
import { testdataDir } from './fixtures.js';

/** One line of testdata/work/work.json, written by the Go tests (work_fixture_test.go). */
interface WorkCase {
	input: string;
	work: number;
	simpleWork: number;
	limit?: number;
	tree?: MfmNode[];
	simpleTree?: MfmNode[];
}

const cases: WorkCase[] = readFileSync(join(testdataDir, 'work', 'work.json'), 'utf8')
	.split('\n')
	.filter((l) => l !== '')
	.map((l) => JSON.parse(l) as WorkCase);

function parseWork(input: string, simple: boolean, limit?: number): { work: number; nodes: MfmNode[] } {
	const state = newState(input, simple, DEFAULT_NEST_LIMIT);
	if (limit !== undefined) state.budget.limit = limit;
	const nodes = state.parseNodes(true);
	// メモの上限は数え方がGo版と違うので、届く入力は期待値に入れていない
	expect(state.budget.memUsed).toBeLessThan(state.budget.memLimit);
	return { work: state.budget.used, nodes };
}

describe('the work matches the Go parser', () => {
	test('the work limit counts UTF-16 code units, as in Go', () => {
		// Go版のTestWorkLimitCountsUTF16Unitsと同じ入力と値
		expect(newState('日本語😀abc', false, DEFAULT_NEST_LIMIT).budget.limit).toBe(2 ** 21 + 32 * 8);
	});

	test('the fixture holds enough cases', () => {
		// 読み込みが空振りして何も比べずに緑にならないよう、件数と上限の場合があることを見る
		expect(cases.length).toBeGreaterThan(2000);
		expect(cases.filter((c) => c.limit !== undefined).length).toBeGreaterThan(500);
		// 非ASCIIを含む入力でなければ、単位の違いは出ない
		expect(cases.filter((c) => /[^\x00-\x7f]/.test(c.input)).length).toBeGreaterThan(1500);
	});

	test('without a limit', () => {
		for (const c of cases) {
			if (c.limit !== undefined) continue;
			const full = parseWork(c.input, false);
			const simple = parseWork(c.input, true);
			if (full.work !== c.work || simple.work !== c.simpleWork) {
				expect([full.work, simple.work], JSON.stringify(c.input)).toStrictEqual([c.work, c.simpleWork]);
			}
		}
	});

	test('with a limit reached in the middle, with the same tree', () => {
		for (const c of cases) {
			if (c.limit === undefined) continue;
			const full = parseWork(c.input, false, c.limit);
			const simple = parseWork(c.input, true, c.limit);
			expect([full.work, simple.work], JSON.stringify(c.input)).toStrictEqual([c.work, c.simpleWork]);
			expect(full.nodes, `limit=${c.limit} input=${JSON.stringify(c.input)}`).toStrictEqual(c.tree);
			expect(simple.nodes, `simple limit=${c.limit} input=${JSON.stringify(c.input)}`).toStrictEqual(c.simpleTree);
		}
	});
});
