export type Kind = "expense" | "income";
export type Snapshot = {
	categories: { id: number; name: string; applies_to: Kind | "both" }[];
	payers: string[];
};
export type Entry = {
	uuid: string;
	kind: Kind;
	amount_cents: number;
	category_id: number;
	date: string;
	store: string;
	payer: string;
	note: string;
	created_at: string;
};

const esc = (s: string) => s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);

const euros = (cents: number) => `${Math.trunc(cents / 100)},${String(cents % 100).padStart(2, "0")}`;
const italianDate = (date: string) => date.split("-").reverse().join("/");

const style = `
:root { color-scheme: light dark; font-family: system-ui, sans-serif; }
body { max-width: 30rem; margin: 0 auto; padding: 1rem; font-size: 1rem; }
h1 { margin: 0 0 .5rem; font-size: 1.4rem; }
.notice, .error { border: 2px solid #d97706; border-radius: .5rem; padding: .75rem; }
.error { border-color: #dc2626; }
nav { display: flex; gap: .5rem; margin: 1rem 0; }
nav a { flex: 1; text-align: center; }
nav a, button, .back { display: block; box-sizing: border-box; min-height: 3rem; padding: .75rem; border: 1px solid; border-radius: .5rem; font: inherit; color: inherit; text-decoration: none; background: transparent; cursor: pointer; }
nav a[aria-current], form button[data-primary] { background: #144fac; border-color: #144fac; color: #fff; }
label { display: block; margin-bottom: .75rem; }
input, select { display: block; box-sizing: border-box; width: 100%; min-height: 3rem; margin-top: .25rem; padding: .5rem; font: inherit; }
form button { width: 100%; }
ul { list-style: none; padding: 0; }
li { display: flex; justify-content: space-between; align-items: center; gap: .75rem; padding: .75rem 0; border-top: 1px solid #8886; overflow-wrap: anywhere; }
li div { min-width: 0; }
li form { flex: none; }
.back { text-align: center; margin-top: 1.5rem; }
`;

type PageData = {
	kind: Kind;
	snapshot: Snapshot;
	entries: Entry[];
	piUrl?: string;
	error?: string;
	/** What was typed, to give it back when the entry is refused. */
	values?: Record<string, string>;
};

export function page({ kind, snapshot, entries, piUrl, error, values = {} }: PageData): string {
	const expense = kind === "expense";
	// en-CA formats as YYYY-MM-DD; the Worker runs in UTC, the household does not.
	const today = new Date().toLocaleDateString("en-CA", { timeZone: "Europe/Rome" });
	const categories = snapshot.categories.filter((c) => c.applies_to === kind || c.applies_to === "both");
	const names = new Map(snapshot.categories.map((c) => [c.id, c.name]));

	const field = (label: string, control: string) => `<label>${label}${control}</label>`;
	const input = (name: string, attrs: string, fallback = "") =>
		`<input name="${name}" value="${esc(values[name] ?? fallback)}" ${attrs}>`;
	const select = (name: string, options: [string | number, string][]) =>
		`<select name="${name}" required><option value="">Scegli…</option>${options
			.map(([value, label]) => {
				const selected = values[name] === String(value) ? " selected" : "";
				return `<option value="${esc(String(value))}"${selected}>${esc(label)}</option>`;
			})
			.join("")}</select>`;
	const tab = (to: Kind, label: string) => `<a href="/?kind=${to}"${to === kind ? ' aria-current="page"' : ""}>${label}</a>`;

	const row = (e: Entry) => `<li><div>
<strong>${e.kind === "expense" ? "Spesa" : "Entrata"} · € ${euros(e.amount_cents)}</strong><br>
${italianDate(e.date)} · ${esc(names.get(e.category_id) ?? "Categoria non più in elenco")} · ${esc(e.payer)}
${[e.store, e.note].filter(Boolean).map((t) => `<br>${esc(t)}`).join("")}
</div><form method="post" action="/delete"><input type="hidden" name="uuid" value="${esc(e.uuid)}"><button>Elimina</button></form></li>`;

	return `<!doctype html>
<html lang="it">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Inbox di emergenza · Sonic Finance</title>
<style>${style}</style>
</head>
<body>
<h1>Inbox di emergenza</h1>
<p class="notice">Sei in modalità emergenza: questa non è l'app. Quello che registri resta in attesa qui finché il Pi non lo importa nell'app.</p>
<nav>${tab("expense", "Spesa")}${tab("income", "Entrata")}</nav>
${error ? `<p class="error" role="alert">${esc(error)}</p>` : ""}
${categories.length === 0 ? `<p class="error">Nessuna categoria disponibile: il Pi non le ha ancora inviate.</p>` : ""}
<form method="post" action="/log">
<input type="hidden" name="kind" value="${kind}">
${field(expense ? "Data" : "Data pagamento", input("date", 'type="date" required', today))}
${field("Importo (€)", input("amount", 'inputmode="decimal" autocomplete="off" required'))}
${field(expense ? "Categoria" : "Motivo", select("category_id", categories.map((c) => [c.id, c.name])))}
${
	expense
		? field("Pagato da", select("payer", snapshot.payers.map((p) => [p, p]))) + field("Negozio", input("store", 'maxlength="100"'))
		: field("Ricevuto da", input("payer", 'maxlength="100" required'))
}
${field("Nota", input("note", 'maxlength="500"'))}
<button data-primary>Salva</button>
</form>
<h2>In attesa (${entries.length})</h2>
${entries.length ? `<ul>${entries.map(row).join("")}</ul>` : "<p>Nessuna registrazione in attesa.</p>"}
${piUrl ? `<a class="back" href="${esc(piUrl)}">Torna all'app (riprova il Pi)</a>` : ""}
</body>
</html>`;
}
