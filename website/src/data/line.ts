/**
 * The line of the landing page. It is the factory that develops keelgate, from keelgate.yml and README.md of
 * evoelsewhere/keelgate-factory: its stations, who works there, and where a ticket goes back to.
 */
export type Kind = 'start' | 'work' | 'check' | 'decide' | 'person';
export type Shape = 'controller' | 'mug' | 'lightbulb' | 'chat' | 'sprout' | 'watering-can';

export interface Station {
  id: string;
  name: string;
  who: string;
  kind: Kind;
  lane: 'issue' | 'pull request';
  does: string;
  /** Where a ticket goes when this station fails it. */
  back?: string;
  avatar?: { shape: Shape; color: 1 | 2 | 3 | 4 | 5 | 6 };
}

const OWNER = { shape: 'mug', color: 5 } as const;

export const STATIONS: Station[] = [
  {
    id: 'ticket',
    name: 'Ticket',
    who: 'GitHub issue',
    kind: 'start',
    lane: 'issue',
    does: 'Someone assigns an issue to the bot. A trigger hears it and starts the first agent.',
  },
  {
    id: 'spec',
    name: 'Spec',
    who: 'Scoper',
    kind: 'work',
    lane: 'issue',
    does: 'Reads the code and writes on the issue what is to be built. A large issue is split into parts.',
    avatar: { shape: 'lightbulb', color: 4 },
  },
  {
    id: 'spec-check',
    name: 'Spec check',
    who: 'Spec verifier',
    kind: 'check',
    lane: 'issue',
    does: 'Tests what the spec claims before anything is built.',
    back: 'spec',
    avatar: { shape: 'controller', color: 1 },
  },
  {
    id: 'spec-review',
    name: 'Spec review',
    who: 'Product owner',
    kind: 'decide',
    lane: 'issue',
    does: 'Decides whether it is worth building. A person can approve it in place of the agent.',
    back: 'spec',
    avatar: OWNER,
  },
  {
    id: 'build',
    name: 'Build',
    who: 'Builder',
    kind: 'work',
    lane: 'pull request',
    does: 'Builds the approved spec in a sandbox and opens the pull request.',
    avatar: { shape: 'watering-can', color: 3 },
  },
  {
    id: 'build-check',
    name: 'Build check',
    who: 'Two reviewers',
    kind: 'check',
    lane: 'pull request',
    does: 'One agent runs the change, another looks for harm. Both must pass it.',
    back: 'build',
    avatar: { shape: 'sprout', color: 2 },
  },
  {
    id: 'qa',
    name: 'QA',
    who: 'QA',
    kind: 'check',
    lane: 'pull request',
    does: 'Uses the change the way a person would, and shows pictures of it.',
    back: 'build',
    avatar: { shape: 'chat', color: 6 },
  },
  {
    id: 'review',
    name: 'Review',
    who: 'Product owner',
    kind: 'decide',
    lane: 'pull request',
    does: 'Decides, line by line, whether the result is what was asked for.',
    back: 'build',
    avatar: OWNER,
  },
  {
    id: 'merge',
    name: 'Merge',
    who: 'A person',
    kind: 'person',
    lane: 'pull request',
    does: 'Reads what every station wrote, and merges on GitHub. That stays with a person.',
  },
];

/** What happens to one ticket: where it is, and a line about it. `back` marks a move against the line. */
export const STORY: { at: string; says: string; back?: boolean }[] = [
  { at: 'ticket', says: 'Issue 170 is assigned to the bot.' },
  { at: 'spec', says: 'The scoper writes a spec on the issue.' },
  { at: 'spec-check', says: 'The verifier finds a claim that the code does not support.' },
  { at: 'spec', says: 'Back to the scoper, who corrects it.', back: true },
  { at: 'spec-check', says: 'The verifier passes the second spec.' },
  { at: 'spec-review', says: 'The product owner approves it.' },
  { at: 'build', says: 'The builder opens a pull request.' },
  { at: 'build-check', says: 'A reviewer sees that a test is missing.' },
  { at: 'build', says: 'Back to the builder, who adds the test.', back: true },
  { at: 'build-check', says: 'Both reviewers pass the change.' },
  { at: 'qa', says: 'QA uses the change and shows how it looks.' },
  { at: 'review', says: 'The product owner accepts the result.' },
  { at: 'merge', says: 'You read it, and you merge.' },
];
