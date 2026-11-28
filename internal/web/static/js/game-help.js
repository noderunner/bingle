// The "?" button and the modal behind it, which the options window's sections
// share (the reactions dock, the Auto-Play Timeout).

import { h } from "./util.js";
import { t as tr, lang } from "./i18n.js";

export function joinList(items) {
	return new Intl.ListFormat(lang).format(items);
}

/** A round "?" button that opens a modal (open: the function that shows it). */
export function helpButton(id, label, open) {
	const btn = h("button", { type: "button", class: "help-button", id, "aria-label": label, title: label, "aria-haspopup": "dialog" }, "?");
	btn.addEventListener("click", (ev) => {
		ev.preventDefault();
		ev.stopPropagation();
		open();
	});
	return btn;
}

/** A modal: a title, then blocks — strings are paragraphs, arrays are lists. */
export function helpModal(id, title, blocks) {
	const old = document.getElementById(id);
	if (old) old.remove();
	const dlg = h("dialog", { id, class: "help-dialog", "aria-label": title });
	const close = h("button", { type: "button", class: "primary", id: `${id}-close` }, tr("react.got_it"));
	close.addEventListener("click", () => dlg.close());
	dlg.append(h("h2", {}, title));
	for (const b of blocks) {
		if (Array.isArray(b)) dlg.append(h("ul", {}, ...b.map((t) => h("li", {}, t))));
		else dlg.append(h("p", {}, b));
	}
	dlg.append(h("div", { class: "row" }, close));
	dlg.addEventListener("close", () => dlg.remove());
	document.body.append(dlg);
	if (typeof dlg.showModal === "function") dlg.showModal();
	else dlg.setAttribute("open", "");
	close.focus();
}
