// A time told to its reader (ADR 0171): in the time zone their account chose, else in their
// browser's own. The zone chosen is written into the page by the server
// (<meta name="bingle-time-zone">) and read at each call, so this module keeps nothing of its own
// across a soft navigation.

import { lang } from "./i18n.js";

/** The zone the account chose, an IANA name, or undefined for the browser's own. */
export function chosenZone() {
	const meta = document.querySelector('meta[name="bingle-time-zone"]');
	const zone = meta ? meta.content : "";
	if (!zone) return undefined;
	try {
		new Intl.DateTimeFormat("en", { timeZone: zone });
		return zone;
	} catch (_) {
		return undefined; // a zone this browser does not know: its own
	}
}

/** The browser's own zone, "" when it does not say. */
export function browserZone() {
	try {
		return Intl.DateTimeFormat().resolvedOptions().timeZone || "";
	} catch (_) {
		return "";
	}
}

/** The zone the reader's times are shown in. */
export function readerZone() {
	return chosenZone() || browserZone();
}

/** A moment (a Date, an ISO string or milliseconds) for the reader, with the options toLocaleString takes. */
export function formatTime(at, options = { dateStyle: "medium", timeStyle: "short" }) {
	const d = at instanceof Date ? at : new Date(at);
	if (Number.isNaN(d.getTime())) return "";
	return d.toLocaleString(lang, { ...options, timeZone: chosenZone() });
}

/** A moment as a datetime-local field holds it ("2026-03-29T14:30"), in the reader's zone. */
export function fieldValue(at) {
	const d = at instanceof Date ? at : new Date(at);
	const parts = {};
	const f = new Intl.DateTimeFormat("en-US", { timeZone: chosenZone(), hourCycle: "h23", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
	for (const p of f.formatToParts(d)) parts[p.type] = p.value;
	return `${parts.year}-${parts.month}-${parts.day}T${parts.hour}:${parts.minute}`;
}

/**
 * Times typed in datetime-local fields, which are wall times in the reader's zone, as a request
 * carries them: in the browser's own zone, moments ({times}); in a zone chosen that is not the
 * browser's, the wall times and the zone ({zone, local}), which the server reads, since it knows
 * that zone's clock changes.
 */
export function typedTimes(values) {
	const zone = chosenZone();
	if (zone && zone !== browserZone()) return { zone, local: values };
	return { times: values.map((v) => new Date(v).toISOString()) };
}
