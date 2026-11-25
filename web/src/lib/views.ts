import type { ViewId } from "../types";

export interface ViewInfo {
  id: ViewId;
  label: string;
  /** one-line explanation, used as a tooltip */
  hint: string;
}

export const VIEWS: readonly ViewInfo[] = [
  { id: "review-requested", label: "Review requested", hint: "Open pull requests waiting for your review" },
  { id: "authored", label: "Created by me", hint: "Pull requests you opened" },
  { id: "involved", label: "Involved", hint: "Pull requests you authored, were asked to review, commented on or were mentioned in" },
  { id: "all", label: "All open PRs", hint: "Open pull requests in every repository you can access" },
];

export function isViewId(v: unknown): v is ViewId {
  return VIEWS.some((x) => x.id === v);
}

export function viewLabel(id: ViewId): string {
  return VIEWS.find((v) => v.id === id)?.label ?? id;
}
