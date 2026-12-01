// The pace at which moves are shown (ADR 0178, docs/ui.md). The server sends each
// selection as it is played; moves that arrive together are held back here and
// shown one at a time, at the pace the player chose.
//
// The queue knows nothing of the game page: it is made from a clock and a show
// function, so a test can give it a clock of its own. It imports nothing from
// game.js, which runs again on a soft navigation while this module does not.

/** The gaps of each pace, in ms: between two impulses, and between two selections of one. */
export const PACES = {
	fast: [400, 250],
	normal: [800, 300],
	slow: [1500, 500],
};

/** The longest a catch-up lasts, from the first move that waits until none does. */
export const CAP_MS = 5000;
/** The same in a timed or real-time game, whose clock does not wait. */
export const TIMED_CAP_MS = 3000;
/** A share of the cap shorter than this shows the rest at once. */
export const LEAST_SHARE_MS = 100;

/** The browser's own clock. */
export const realClock = {
	now: () => performance.now(),
	after: (ms, fn) => setTimeout(fn, ms),
	cancel: (id) => clearTimeout(id),
};

/**
 * A clock that moves only when told, for tests: advance(ms) runs, in order, what
 * falls due.
 */
export function handClock() {
	let t = 0;
	let next = 1;
	const timers = new Map();
	const clock = {
		now: () => t,
		after: (ms, fn) => {
			const id = next++;
			timers.set(id, { at: t + Math.max(0, ms), fn });
			return id;
		},
		cancel: (id) => timers.delete(id),
		advance: (ms) => {
			const end = t + ms;
			for (;;) {
				let due = null;
				for (const [id, x] of timers) if (x.at <= end && (!due || x.at < due[1].at)) due = [id, x];
				if (!due) break;
				timers.delete(due[0]);
				t = due[1].at;
				due[1].fn();
			}
			t = end;
		},
		pending: () => timers.size,
	};
	return clock;
}

/**
 * The queue between what arrives and what is shown.
 *
 *   clock      {now, after, cancel}
 *   show(group, {last, current})  shows a group of items, in order; `last` when nothing
 *              waits behind it, and current() false once the queue was emptied without it
 *   gaps()     the pace's [impulse gap, selection gap], or null for none: shown as they come
 *   cap()      the longest a catch-up may last
 *   join(a, b) whether b is shown together with a (a selection inside an impulse whose end is
 *              what can be read of it)
 *
 * Items carry `ply`. One is due one gap after the one before it was shown: the impulse gap
 * when it starts another ply, the selection gap when it goes on with the ply shown.
 */
export function makeQueue({ clock, show, gaps, cap, join = () => false }) {
	const items = [];
	let lastAt = -Infinity; // when the last group was shown
	let lastPly = null; // its ply
	let start = null; // when the catch-up began: the first item that had to wait
	let timer = null;
	let epoch = 0; // moves on when the queue is emptied, so a show still on the chain knows
	let chain = Promise.resolve();

	const gapFor = (item, g) => (lastPly !== null && item.ply === lastPly ? g[1] : g[0]);

	function take() {
		const group = [items.shift()];
		while (items.length && join(group[group.length - 1], items[0])) group.push(items.shift());
		return group;
	}

	function showGroup(group) {
		lastAt = clock.now();
		lastPly = group[group.length - 1].ply;
		const last = items.length === 0;
		const e = epoch;
		const current = () => e === epoch;
		chain = chain.then(() => (current() ? show(group, { last, current }) : undefined)).catch(() => {});
		if (last) start = null;
		return chain;
	}

	function stopTimer() {
		if (timer !== null) clock.cancel(timer);
		timer = null;
	}

	function pump() {
		timer = null;
		while (items.length) {
			const g = gaps();
			if (!g) return flush();
			let gap = gapFor(items[0], g);
			if (start !== null) {
				const share = (start + cap() - lastAt) / items.length;
				if (share < LEAST_SHARE_MS) return flush();
				gap = Math.min(gap, share);
			}
			const now = clock.now();
			if (now < lastAt + gap) {
				if (start === null) start = now;
				timer = clock.after(lastAt + gap - now, pump);
				return chain;
			}
			showGroup(take());
		}
		return chain;
	}

	/** Shows everything waiting, now. Resolves once it is shown. */
	function flush() {
		stopTimer();
		while (items.length) showGroup(take());
		start = null;
		return chain;
	}

	return {
		/** An item arrives; `now` shows it at once, with all that waits ahead of it. */
		push(item, { now = false } = {}) {
			items.push(item);
			if (now || !gaps()) return flush();
			// Each arrival shrinks the share of the cap the others wait: plan again.
			stopTimer();
			return pump();
		},
		flush,
		/** Drops what waits, and what is on its way to being shown. */
		clear() {
			stopTimer();
			items.length = 0;
			start = null;
			epoch++;
		},
		/** Drops the items keep() says no to (what a load already shows), and gives those kept. */
		drop(keep) {
			const kept = items.filter(keep);
			items.length = 0;
			items.push(...kept);
			return kept;
		},
		waiting: () => items.length,
		/** Resolves once every show begun has ended. */
		settled: () => chain,
	};
}
