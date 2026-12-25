import { useEffect, useMemo, useState, type FormEvent, type MouseEvent } from "react";
import type { Collection, DocumentSummary } from "../api";

type Props = {
  collections: Collection[];
  selectedID: string;
  documentsByCollection: Record<string, DocumentSummary[]>;
  canManage: boolean;
  onSelect: (collectionID: string) => void;
  onOpenDocument: (collectionID: string, document: DocumentSummary) => void;
  onCreate: (name: string) => Promise<void>;
  onRename: (collectionID: string, name: string) => Promise<void>;
  onDelete: (collectionID: string) => Promise<void>;
};

type MenuState = {
  collectionID: string;
  x: number;
  y: number;
};

export function CollectionsNav({
  collections,
  selectedID,
  documentsByCollection,
  canManage,
  onSelect,
  onOpenDocument,
  onCreate,
  onRename,
  onDelete,
}: Props) {
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [menu, setMenu] = useState<MenuState | null>(null);
  const [creating, setCreating] = useState(false);
  const [renaming, setRenaming] = useState<Collection | null>(null);
  const [deleting, setDeleting] = useState<Collection | null>(null);
  const [name, setName] = useState("");
  const [pending, setPending] = useState(false);
  const [formError, setFormError] = useState("");

  const selected = useMemo(
    () => collections.find((collection) => collection.id === selectedID) ?? null,
    [collections, selectedID],
  );

  useEffect(() => {
    if (!selectedID) {
      return;
    }
    setExpanded((current) => ({ ...current, [selectedID]: true }));
  }, [selectedID]);

  useEffect(() => {
    function closeMenu() {
      setMenu(null);
    }
    window.addEventListener("click", closeMenu);
    window.addEventListener("scroll", closeMenu, true);
    return () => {
      window.removeEventListener("click", closeMenu);
      window.removeEventListener("scroll", closeMenu, true);
    };
  }, []);

  function toggleExpanded(collectionID: string) {
    setExpanded((current) => ({ ...current, [collectionID]: !current[collectionID] }));
  }

  function openMenu(event: MouseEvent, collectionID: string) {
    event.preventDefault();
    event.stopPropagation();
    setMenu({ collectionID, x: event.clientX, y: event.clientY });
  }

  async function submitName(event: FormEvent) {
    event.preventDefault();
    const nextName = name.trim();
    if (!nextName) {
      setFormError("Enter a collection name.");
      return;
    }
    setPending(true);
    setFormError("");
    try {
      if (creating) {
        await onCreate(nextName);
        setCreating(false);
      } else if (renaming) {
        await onRename(renaming.id, nextName);
        setRenaming(null);
      }
      setName("");
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Unable to save collection");
    } finally {
      setPending(false);
    }
  }

  async function confirmDelete() {
    if (!deleting) {
      return;
    }
    setPending(true);
    setFormError("");
    try {
      await onDelete(deleting.id);
      setDeleting(null);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Unable to delete collection");
    } finally {
      setPending(false);
    }
  }

  return (
    <aside className="flex min-h-[18rem] flex-col rounded-2xl border border-slate-200 bg-white lg:min-h-[32rem]">
      <div className="flex items-center justify-between border-b border-slate-100 px-3 py-3">
        <h2 className="text-sm font-semibold text-slate-700">Collections</h2>
        {canManage ? (
          <button
            type="button"
            className="rounded-md px-2 py-1 text-xs font-medium text-teal-800 hover:bg-teal-50"
            onClick={() => {
              setCreating(true);
              setRenaming(null);
              setName("");
              setFormError("");
            }}
          >
            + New Collection
          </button>
        ) : null}
      </div>

      {collections.length === 0 ? (
        <p className="px-3 py-4 text-sm text-slate-500">No collections yet. Create a collection to start adding documents.</p>
      ) : (
        <ul className="flex-1 overflow-y-auto py-2" role="tree" aria-label="Collections">
          {collections.map((collection) => {
            const isSelected = collection.id === selectedID;
            const isExpanded = Boolean(expanded[collection.id]);
            const documents = documentsByCollection[collection.id] ?? [];
            const count = collection.document_count ?? documents.length;
            return (
              <li key={collection.id} role="none">
                <div
                  role="treeitem"
                  aria-expanded={isExpanded}
                  aria-selected={isSelected}
                  aria-label={`${collection.name} (${count})`}
                  className={`mx-2 flex items-center gap-1 rounded-md px-1 py-1 text-sm ${
                    isSelected ? "bg-slate-100 text-slate-900" : "text-slate-700 hover:bg-slate-50"
                  }`}
                  onContextMenu={(event) => canManage && openMenu(event, collection.id)}
                >
                  <button
                    type="button"
                    className="flex h-6 w-6 items-center justify-center rounded text-slate-500 hover:bg-slate-200"
                    aria-label={`${isExpanded ? "Collapse" : "Expand"} ${collection.name}`}
                    onClick={() => toggleExpanded(collection.id)}
                  >
                    <span aria-hidden="true">{isExpanded ? "▾" : "▸"}</span>
                  </button>
                  <button
                    type="button"
                    className="flex min-w-0 flex-1 items-center gap-2 rounded px-1 py-0.5 text-left"
                    onClick={() => onSelect(collection.id)}
                  >
                    <FolderIcon open={isExpanded || isSelected} />
                    <span className="truncate">{collection.name}</span>
                    <span className="ml-auto shrink-0 text-xs text-slate-500">({count})</span>
                  </button>
                  {canManage ? (
                    <button
                      type="button"
                      className="rounded px-1.5 py-0.5 text-xs text-slate-500 hover:bg-slate-200"
                      aria-label={`Actions for ${collection.name}`}
                      onClick={(event) => openMenu(event, collection.id)}
                    >
                      ···
                    </button>
                  ) : null}
                </div>
                {isExpanded ? (
                  <ul className="mb-1 ml-8 mr-2" role="group">
                    {documents.length === 0 ? (
                      <li className="px-2 py-1 text-xs text-slate-400">No documents</li>
                    ) : (
                      documents.map((document) => (
                        <li key={document.id}>
                          <button
                            type="button"
                            className="flex w-full items-center gap-2 rounded px-2 py-1 text-left text-xs text-slate-600 hover:bg-slate-50"
                            onClick={() => onOpenDocument(collection.id, document)}
                          >
                            <FileIcon />
                            <span className="truncate">{document.filename}</span>
                          </button>
                        </li>
                      ))
                    )}
                  </ul>
                ) : null}
              </li>
            );
          })}
        </ul>
      )}

      {menu && canManage ? (
        <div
          className="fixed z-20 w-40 rounded-lg border border-slate-200 bg-white py-1 shadow-lg"
          style={{ left: menu.x, top: menu.y }}
          role="menu"
        >
          <button
            type="button"
            className="block w-full px-3 py-1.5 text-left text-sm text-slate-700 hover:bg-slate-50"
            role="menuitem"
            onClick={() => {
              const collection = collections.find((item) => item.id === menu.collectionID) ?? null;
              setRenaming(collection);
              setCreating(false);
              setName(collection?.name ?? "");
              setFormError("");
              setMenu(null);
            }}
          >
            Rename
          </button>
          <button
            type="button"
            className="block w-full px-3 py-1.5 text-left text-sm text-rose-700 hover:bg-rose-50"
            role="menuitem"
            onClick={() => {
              setDeleting(collections.find((item) => item.id === menu.collectionID) ?? null);
              setFormError("");
              setMenu(null);
            }}
          >
            Delete
          </button>
        </div>
      ) : null}

      {creating || renaming ? (
        <div className="fixed inset-0 z-30 flex items-center justify-center bg-slate-900/30 px-4">
          <form className="w-full max-w-sm rounded-2xl bg-white p-4 shadow-xl" onSubmit={(event) => void submitName(event)}>
            <h3 className="text-sm font-semibold text-slate-800">{creating ? "New Collection" : "Rename collection"}</h3>
            <label className="mt-3 block text-xs font-medium text-slate-600" htmlFor="collection-name">
              Collection name
            </label>
            <input
              id="collection-name"
              className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm"
              value={name}
              onChange={(event) => setName(event.target.value)}
              autoFocus
            />
            {formError ? <p className="mt-2 text-xs text-rose-700">{formError}</p> : null}
            <div className="mt-4 flex justify-end gap-2">
              <button
                type="button"
                className="rounded-lg border border-slate-300 px-3 py-1.5 text-sm"
                onClick={() => {
                  setCreating(false);
                  setRenaming(null);
                  setFormError("");
                }}
              >
                Cancel
              </button>
              <button className="rounded-lg bg-teal-700 px-3 py-1.5 text-sm text-white disabled:opacity-60" type="submit" disabled={pending}>
                {creating ? "Create" : "Save"}
              </button>
            </div>
          </form>
        </div>
      ) : null}

      {deleting ? (
        <div className="fixed inset-0 z-30 flex items-center justify-center bg-slate-900/30 px-4">
          <div className="w-full max-w-sm rounded-2xl bg-white p-4 shadow-xl" role="dialog" aria-labelledby="delete-collection-title">
            <h3 id="delete-collection-title" className="text-sm font-semibold text-slate-800">
              Delete collection
            </h3>
            <p className="mt-2 text-sm text-slate-600">
              Delete <span className="font-medium">{deleting.name}</span> and its documents? This cannot be undone.
            </p>
            {formError ? <p className="mt-2 text-xs text-rose-700">{formError}</p> : null}
            <div className="mt-4 flex justify-end gap-2">
              <button type="button" className="rounded-lg border border-slate-300 px-3 py-1.5 text-sm" onClick={() => setDeleting(null)}>
                Cancel
              </button>
              <button
                type="button"
                className="rounded-lg bg-rose-700 px-3 py-1.5 text-sm text-white disabled:opacity-60"
                disabled={pending}
                onClick={() => void confirmDelete()}
              >
                Delete collection
              </button>
            </div>
          </div>
        </div>
      ) : null}

      {selected ? <p className="sr-only">Selected collection {selected.name}</p> : null}
    </aside>
  );
}

function FolderIcon({ open }: { open: boolean }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 20 20" className={`h-4 w-4 shrink-0 ${open ? "text-amber-500" : "text-amber-600"}`}>
      {open ? (
        <path
          fill="currentColor"
          d="M2.5 5.5A1.5 1.5 0 0 1 4 4h3.2c.3 0 .6.1.8.4L9.2 6H16a1.5 1.5 0 0 1 1.5 1.5v.7H4.2L2.5 14.5V5.5Zm1.2 9.2 1.6-6.2H18l-1.5 5.8A1.5 1.5 0 0 1 15 16H5.2a1.5 1.5 0 0 1-1.5-1.3Z"
        />
      ) : (
        <path
          fill="currentColor"
          d="M2.5 5.5A1.5 1.5 0 0 1 4 4h3.1c.4 0 .7.2.9.5L9.2 6H16A1.5 1.5 0 0 1 17.5 7.5v7A1.5 1.5 0 0 1 16 16H4a1.5 1.5 0 0 1-1.5-1.5v-9Z"
        />
      )}
    </svg>
  );
}

function FileIcon() {
  return (
    <svg aria-hidden="true" viewBox="0 0 20 20" className="h-3.5 w-3.5 shrink-0 text-slate-400">
      <path fill="currentColor" d="M5 2.5h6.2L16 7.3V17a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 4 17V4A1.5 1.5 0 0 1 5.5 2.5H5Zm6 1.2V8h4.2L11 3.7Z" />
    </svg>
  );
}
