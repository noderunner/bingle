// The keys of the game page: Enter submits the pending move, Escape and
// Backspace take it back, the arrows, Home and End walk the history.

import { S, inAnalysis, activeBuilder } from "./game-state.js";
import { exitAnalysis } from "./game-analysis.js";

// The page's functions the keys call. A soft navigation runs game.js again but
// not this module, so initKeyboard sets them anew, and adds the listener the
// page's navigation removed on the way out.
let isMyImpulse = null;
let submitMove = null;
let resetMove = null;
let closeUnitInfo = null;
let goBack = null;
let stepHistory = null;
let viewMove = null;

export function initKeyboard(deps) {
	({ isMyImpulse, submitMove, resetMove, closeUnitInfo, goBack, stepHistory, viewMove } = deps);
	document.addEventListener("keydown", onKeydown);
}

function onKeydown(ev) {
	if (ev.target && /^(input|textarea|select)$/i.test(ev.target.tagName)) return;
	if (ev.metaKey || ev.ctrlKey || ev.altKey) return;
	switch (ev.key) {
		case "Enter":
			if (!inAnalysis() && isMyImpulse() && S.builder.complete() && !S.busy) submitMove();
			break;
		case "Escape":
			if (activeBuilder().manualGestures().length) resetMove();
			else if (S.unitInfo) closeUnitInfo();
			else if (inAnalysis()) exitAnalysis();
			break;
		case "Backspace":
			if (activeBuilder().manualGestures().length) {
				ev.preventDefault();
				goBack();
			}
			break;
		case "ArrowLeft":
			stepHistory(-1);
			break;
		case "ArrowRight":
			stepHistory(1);
			break;
		case "Home":
			viewMove(0);
			break;
		case "End":
			viewMove(null);
			break;
		default:
	}
}
