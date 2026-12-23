// The folder tree behind the file browser: built from flat paths, then flattened to the rows on screen.

import type { SkillFileEntry } from '@keelgate/shared/api';

export interface FileNode {
  kind: 'file';
  name: string;
  path: string;
  file: SkillFileEntry;
}

export interface FolderNode {
  kind: 'folder';
  name: string;
  path: string;
  children: TreeNode[];
  /** Files below, at any depth. */
  count: number;
  size: number;
}

export type TreeNode = FileNode | FolderNode;

export interface TreeRow {
  node: TreeNode;
  level: number;
  position: number;
  siblings: number;
  parent: string | undefined;
  expanded: boolean | undefined;
}

/** Skills and plugins are read from their entry file, so it leads its folder. */
const LEADS = new Set(['SKILL.md', 'README.md']);

function rank(node: TreeNode): number {
  if (node.kind === 'file' && LEADS.has(node.name)) return 0;
  return node.kind === 'folder' ? 1 : 2;
}

function finish(folder: FolderNode) {
  folder.children.sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name));
  for (const child of folder.children) {
    if (child.kind === 'folder') finish(child);
    folder.count += child.kind === 'folder' ? child.count : 1;
    folder.size += child.kind === 'folder' ? child.size : child.file.size;
  }
}

export function buildTree(files: SkillFileEntry[]): TreeNode[] {
  const root: FolderNode = {
    kind: 'folder',
    name: '',
    path: '',
    children: [],
    count: 0,
    size: 0,
  };
  const folders = new Map<string, FolderNode>([['', root]]);
  for (const file of files) {
    const parts = file.path.split('/');
    let folder = root;
    for (const name of parts.slice(0, -1)) {
      const path = folder.path ? `${folder.path}/${name}` : name;
      let next = folders.get(path);
      if (!next) {
        next = { kind: 'folder', name, path, children: [], count: 0, size: 0 };
        folders.set(path, next);
        folder.children.push(next);
      }
      folder = next;
    }
    folder.children.push({ kind: 'file', name: parts.at(-1)!, path: file.path, file });
  }
  finish(root);
  return root.children;
}

/** The folders that hold `path`, outermost first. */
export function ancestors(path: string): string[] {
  const parts = path.split('/').slice(0, -1);
  return parts.map((_, i) => parts.slice(0, i + 1).join('/'));
}

export function flatten(
  nodes: TreeNode[],
  isOpen: (folder: FolderNode) => boolean,
  level = 1,
  parent?: string,
): TreeRow[] {
  return nodes.flatMap((node, i) => {
    const expanded = node.kind === 'folder' ? isOpen(node) : undefined;
    const row = {
      node,
      level,
      position: i + 1,
      siblings: nodes.length,
      parent,
      expanded,
    };
    return node.kind === 'folder' && expanded
      ? [row, ...flatten(node.children, isOpen, level + 1, node.path)]
      : [row];
  });
}
