import type { Citation } from "./api";

type Mention = Citation & { count: number };

export function CitationList({ citations }: { citations: Citation[] }) {
  const mentions = uniqueMentions(citations);
  if (mentions.length === 0) {
    return null;
  }

  return (
    <div className="mt-4 rounded-xl border border-teal-100 bg-teal-50 p-3">
      <h3 className="text-xs font-semibold uppercase tracking-wide text-teal-800">Citations</h3>
      <ul className="mt-2 flex flex-wrap gap-2">
        {mentions.map((citation, index) => {
          const excerpt = shortExcerpt(citation.content);
          const label = citation.filename || "Source";
          return (
            <li key={citation.document_id || citation.chunk_id} className="group relative">
              <button
                type="button"
                className="rounded-full border border-teal-200 bg-white px-2.5 py-1 text-xs font-medium text-teal-900 hover:bg-teal-100"
                title={excerpt}
                aria-label={`${label} citation`}
              >
                [{index + 1}] {label}
                {citation.count > 1 ? ` · ${citation.count} excerpts` : ""}
              </button>
              {excerpt ? (
                <span
                  role="tooltip"
                  className="pointer-events-none absolute bottom-full left-0 z-10 mb-2 hidden w-64 rounded-lg border border-slate-200 bg-white p-2 text-left text-xs text-slate-600 shadow-lg group-hover:block group-focus-within:block"
                >
                  {excerpt}
                </span>
              ) : null}
            </li>
          );
        })}
      </ul>
    </div>
  );
}

function uniqueMentions(citations: Citation[]): Mention[] {
  const mentions = new Map<string, Mention>();
  for (const citation of citations) {
    const key = citation.document_id || citation.filename || citation.chunk_id;
    const existing = mentions.get(key);
    if (existing) {
      existing.count += 1;
      continue;
    }
    mentions.set(key, { ...citation, count: 1 });
  }
  return [...mentions.values()];
}

function shortExcerpt(content?: string) {
  const compact = (content ?? "").replace(/\s+/g, " ").trim();
  if (!compact) {
    return "";
  }
  if (compact.length <= 140) {
    return compact;
  }
  return `${compact.slice(0, 137).trimEnd()}...`;
}
