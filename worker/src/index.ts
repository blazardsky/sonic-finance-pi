import { page, type Entry, type Snapshot } from "./page";
import { readEntry, readSnapshotBody } from "./validate";

// No auth here: the whole hostname sits behind Cloudflare Access.
export default {
	async fetch(request, env): Promise<Response> {
		const url = new URL(request.url);
		const route = `${request.method} ${url.pathname}`;

		// Access authenticates by cookie, so another site's page must not be able to write. The Pi sends no Origin.
		const origin = request.headers.get("Origin");
		if (request.method !== "GET" && origin && origin !== url.origin) return new Response("Forbidden", { status: 403 });

		const render = async (kind: string | null, extra: { error?: string; values?: Record<string, string> } = {}) => {
			const { results } = await listEntries(env.DB);
			const body = page({
				kind: kind === "income" ? "income" : "expense",
				snapshot: await readSnapshot(env.DB),
				entries: results,
				piUrl: env.PI_URL,
				...extra,
			});
			return html(body, extra.error ? 400 : 200);
		};

		switch (route) {
			case "GET /":
				return render(url.searchParams.get("kind"));

			case "POST /log": {
				const values = await readForm(request);
				const entry = readEntry(values, await readSnapshot(env.DB));
				if (typeof entry === "string") return render(values.kind, { error: entry, values });
				await env.DB.prepare(
					"INSERT INTO entry (uuid, kind, amount_cents, category_id, date, store, payer, note, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
				)
					.bind(
						crypto.randomUUID(),
						entry.kind,
						entry.amount_cents,
						entry.category_id,
						entry.date,
						entry.store,
						entry.payer,
						entry.note,
						new Date().toISOString(),
					)
					.run();
				// Redirect so that a reload does not log it twice.
				return seeOther(`/?kind=${entry.kind}`);
			}

			case "POST /delete":
				await deleteEntries(env.DB, [(await readForm(request)).uuid ?? ""]);
				return seeOther("/");

			case "GET /api/pending":
				return Response.json((await listEntries(env.DB)).results);

			case "POST /api/delete": {
				const uuids = (await readJson(request))?.uuids;
				if (!Array.isArray(uuids) || !uuids.every((u) => typeof u === "string"))
					return new Response("Bad request", { status: 400 });
				await deleteEntries(env.DB, uuids);
				return new Response(null, { status: 204 });
			}

			case "PUT /api/snapshot": {
				const read = readSnapshotBody(await readJson(request));
				if (!read) return new Response("Bad request", { status: 400 });
				await env.DB.prepare("INSERT OR REPLACE INTO snapshot (id, categories, payers) VALUES (1, ?, ?)")
					.bind(JSON.stringify(read.snapshot.categories), JSON.stringify(read.snapshot.payers))
					.run();
				return Response.json({ dropped: read.dropped });
			}

			default:
				return new Response("Not found", { status: 404 });
		}
	},
} satisfies ExportedHandler<Env>;

const listEntries = (db: D1Database) =>
	db
		.prepare("SELECT uuid, kind, amount_cents, category_id, date, store, payer, note, created_at FROM entry ORDER BY rowid")
		.all<Entry>();

// json_each keeps this one bound parameter however many UUIDs arrive (D1 caps parameters at 100).
const deleteEntries = (db: D1Database, uuids: string[]) =>
	db.prepare("DELETE FROM entry WHERE uuid IN (SELECT value FROM json_each(?))").bind(JSON.stringify(uuids)).run();

async function readSnapshot(db: D1Database): Promise<Snapshot> {
	const row = await db.prepare("SELECT categories, payers FROM snapshot").first<{ categories: string; payers: string }>();
	return row ? { categories: JSON.parse(row.categories), payers: JSON.parse(row.payers) } : { categories: [], payers: [] };
}

const readJson = (request: Request): Promise<any> => request.json().catch(() => null);

async function readForm(request: Request): Promise<Record<string, string>> {
	const data = await request.formData().catch(() => new FormData());
	return Object.fromEntries([...data].filter((e): e is [string, string] => typeof e[1] === "string"));
}

const seeOther = (location: string) => new Response(null, { status: 303, headers: { Location: location } });

function html(body: string, status: number): Response {
	return new Response(body, {
		status,
		headers: {
			"Content-Type": "text/html; charset=utf-8",
			"Cache-Control": "no-store",
			"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'",
		},
	});
}
