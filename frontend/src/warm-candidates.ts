export type WarmCandidate = {
  id: string;
  episode: number;
  priority: number;
  seconds: number;
};

export function recommendationCandidates(
  ids: string[],
  visible: Set<string>,
  near: Set<string>,
  focused: string,
  limit: number,
): WarmCandidate[] {
  const ordered = [
    ...(focused ? [focused] : []),
    ...ids.filter(id => visible.has(id)),
    ...ids.filter(id => near.has(id)),
    ...ids,
  ];
  return [...new Set(ordered)].slice(0, limit).map(id => ({
    id,
    episode: 1,
    priority: id === focused ? 1 : visible.has(id) ? 4 : near.has(id) ? 5 : 6,
    seconds: id === focused ? 12 : visible.has(id) ? 10 : 8,
  }));
}
