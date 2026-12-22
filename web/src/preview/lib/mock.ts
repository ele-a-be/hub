import type { TranslationKey } from './i18n';

export type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'neutral';

export type TaskStatus = 'running' | 'waiting' | 'completed' | 'failed';
export type TaskFilter = 'all' | TaskStatus;

export type TaskBadge = {
  key: TranslationKey;
  tone: Tone;
};

export type MockTask = {
  id: string;
  titleKey: TranslationKey;
  snippetKey: TranslationKey;
  repo: string;
  agent: 'plan' | 'build';
  worker: string;
  model: string;
  branch: string;
  status: TaskStatus;
  statusKey: TranslationKey;
  badges: TaskBadge[];
  minutesAgo: number;
  planForm: boolean;
  permission?: { command: string };
  userMsgKey: TranslationKey;
  agentMsgKey: TranslationKey;
};

export const tasks: MockTask[] = [
  {
    id: 'tsk_26_sUxblxAVK',
    titleKey: 'task.1.title',
    snippetKey: 'task.1.snippet',
    repo: 'ele-a-be/hub',
    agent: 'plan',
    worker: 'tower-worker',
    model: 'deepseek-v4.1',
    branch: 'agent/tsk_26_sUxblxAVK',
    status: 'waiting',
    statusKey: 'status.planQuestions',
    badges: [{ key: 'status.plan', tone: 'info' }],
    minutesAgo: 2,
    planForm: true,
    userMsgKey: 'task.1.userMsg',
    agentMsgKey: 'task.1.snippet',
  },
  {
    id: 'tsk_27_previewGal',
    titleKey: 'task.2.title',
    snippetKey: 'task.2.snippet',
    repo: 'ele-a-be/hub',
    agent: 'build',
    worker: 'laptop-worker',
    model: 'deepseek-v4.1',
    branch: 'agent/tsk_27_preview',
    status: 'running',
    statusKey: 'status.agentWorking',
    badges: [],
    minutesAgo: 8,
    planForm: false,
    userMsgKey: 'task.2.userMsg',
    agentMsgKey: 'task.2.agentMsg',
  },
  {
    id: 'tsk_25_gothicBench',
    titleKey: 'task.3.title',
    snippetKey: 'task.3.snippet',
    repo: 'gaming',
    agent: 'build',
    worker: 'cl4nk',
    model: 'deepseek-v4.1',
    branch: 'agent/tsk_25_gothic',
    status: 'waiting',
    statusKey: 'status.permission',
    badges: [],
    minutesAgo: 21,
    planForm: false,
    permission: {
      command: 'pwsh -File scripts/benchmark.ps1 -Label gothic-baseline -SaveGuard',
    },
    userMsgKey: 'task.3.userMsg',
    agentMsgKey: 'task.3.agentMsg',
  },
  {
    id: 'tsk_24_maintenance',
    titleKey: 'task.4.title',
    snippetKey: 'task.4.snippet',
    repo: 'ele-a-be/hub',
    agent: 'build',
    worker: 'vps1-light',
    model: 'deepseek-v4.1',
    branch: 'agent/tsk_24_maintenance',
    status: 'completed',
    statusKey: 'status.completed',
    badges: [
      { key: 'status.reviewApproved', tone: 'ok' },
      { key: 'status.kbCaptured', tone: 'neutral' },
    ],
    minutesAgo: 26 * 60,
    planForm: false,
    userMsgKey: 'task.4.userMsg',
    agentMsgKey: 'task.4.agentMsg',
  },
  {
    id: 'tsk_23_previewTtl',
    titleKey: 'task.5.title',
    snippetKey: 'task.5.snippet',
    repo: 'ele-a-be/app-template',
    agent: 'build',
    worker: 'tower-worker',
    model: 'deepseek-v4.1',
    branch: 'fix/preview-ttl',
    status: 'failed',
    statusKey: 'status.failed',
    badges: [],
    minutesAgo: 30 * 60,
    planForm: false,
    userMsgKey: 'task.5.userMsg',
    agentMsgKey: 'task.5.agentMsg',
  },
];

export const taskFilters: { id: TaskFilter; key: TranslationKey }[] = [
  { id: 'all', key: 'tasks.filter.all' },
  { id: 'running', key: 'tasks.filter.running' },
  { id: 'waiting', key: 'tasks.filter.waiting' },
  { id: 'completed', key: 'tasks.filter.completed' },
  { id: 'failed', key: 'tasks.filter.failed' },
];

export function statusTone(status: TaskStatus): Tone {
  if (status === 'failed') return 'danger';
  if (status === 'waiting') return 'warn';
  if (status === 'completed') return 'ok';
  return 'info';
}

export type ServiceInfo = {
  id: string;
  name: string;
  nameKey?: TranslationKey;
  active: boolean;
};

export const services: ServiceInfo[] = [
  { id: 'tailscaled', name: 'Tailscale', active: true },
  { id: 'sshd', name: 'OpenSSH', active: true },
  { id: 'restic-backup.timer', name: 'Restic', nameKey: 'overview.service.restic', active: true },
  { id: 'hub', name: 'Hub', active: true },
];

export type UsageMeter = {
  key: TranslationKey;
  percent: number;
  resetKind: 'clock' | 'weekday';
  resetMinutes: number;
};

export const usageMeters: UsageMeter[] = [
  { key: 'overview.usage.rolling', percent: 38, resetKind: 'clock', resetMinutes: 95 },
  { key: 'overview.usage.weekly', percent: 62, resetKind: 'weekday', resetMinutes: 2 * 24 * 60 },
  { key: 'overview.usage.monthly', percent: 41, resetKind: 'weekday', resetMinutes: 9 * 24 * 60 },
];

export const workers = [
  { id: 'vps1', kind: 'light', status: 'online' as const },
  { id: 'tower-worker', kind: 'heavy', status: 'online' as const },
  { id: 'laptop-worker', kind: 'heavy', status: 'standby' as const },
];

export type MockConceptType = 'architecture' | 'infra' | 'runbook' | 'reference' | 'decision';

export type MockConcept = {
  id: string;
  titleKey: TranslationKey;
  descKey: TranslationKey;
  type: MockConceptType;
  typeKey: TranslationKey;
  status: 'stable';
  tags: string[];
  score: number;
  source: string;
  minutesAgo: number;
};

export const concepts: MockConcept[] = [
  {
    id: 'projects/infra/vps1',
    titleKey: 'kb.1.title',
    descKey: 'kb.1.desc',
    type: 'infra',
    typeKey: 'kb.type.infra',
    status: 'stable',
    tags: ['infra', 'vps1', 'tailscale'],
    score: 32,
    source: 'projects/infra/vps1.md',
    minutesAgo: 4 * 24 * 60,
  },
  {
    id: 'projects/infra/workers',
    titleKey: 'kb.2.title',
    descKey: 'kb.2.desc',
    type: 'architecture',
    typeKey: 'kb.type.architecture',
    status: 'stable',
    tags: ['workers', 'routing'],
    score: 27,
    source: 'projects/infra/workers.md',
    minutesAgo: 6 * 24 * 60,
  },
  {
    id: 'projects/infra/gaming-automation',
    titleKey: 'kb.3.title',
    descKey: 'kb.3.desc',
    type: 'runbook',
    typeKey: 'kb.type.runbook',
    status: 'stable',
    tags: ['gaming', 'benchmarks'],
    score: 24,
    source: 'projects/infra/gaming-automation.md',
    minutesAgo: 2 * 24 * 60,
  },
  {
    id: 'projects/infra/github-app',
    titleKey: 'kb.4.title',
    descKey: 'kb.4.desc',
    type: 'architecture',
    typeKey: 'kb.type.architecture',
    status: 'stable',
    tags: ['github', 'webhooks'],
    score: 21,
    source: 'projects/infra/github-app.md',
    minutesAgo: 11 * 24 * 60,
  },
  {
    id: 'projects/infra/knowledge',
    titleKey: 'kb.5.title',
    descKey: 'kb.5.desc',
    type: 'reference',
    typeKey: 'kb.type.reference',
    status: 'stable',
    tags: ['knowledge', 'okf'],
    score: 18,
    source: 'projects/infra/knowledge.md',
    minutesAgo: 9 * 24 * 60,
  },
  {
    id: 'projects/infra/hub-ui-decisions',
    titleKey: 'kb.6.title',
    descKey: 'kb.6.desc',
    type: 'decision',
    typeKey: 'kb.type.decision',
    status: 'stable',
    tags: ['hub', 'ui', 'design'],
    score: 15,
    source: 'projects/infra/hub-ui-decisions.md',
    minutesAgo: 24 * 60,
  },
];

export const kbTypes: { id: MockConceptType | ''; key: TranslationKey }[] = [
  { id: '', key: 'kb.all' },
  { id: 'architecture', key: 'kb.type.architecture' },
  { id: 'infra', key: 'kb.type.infra' },
  { id: 'runbook', key: 'kb.type.runbook' },
  { id: 'reference', key: 'kb.type.reference' },
  { id: 'decision', key: 'kb.type.decision' },
];

export type MockApp = {
  id: 'recipes' | 'home' | 'notes';
  nameKey: TranslationKey;
  host: string;
  url: string;
  health: 'healthy' | 'degraded';
  status: 'running';
  revision: string;
  ref: string;
  previewCount: number;
  revisionCount: number;
  port: number;
  previous?: string;
  minutesAgo: number;
  revisions: { sha: string; ref: string; minutesAgo: number }[];
};

export const apps: MockApp[] = [
  {
    id: 'recipes',
    nameKey: 'app.recipes',
    host: 'recipes.ele-a.be',
    url: 'https://recipes.ele-a.be',
    health: 'healthy',
    status: 'running',
    revision: '7c3a2f1',
    ref: 'main',
    previewCount: 2,
    revisionCount: 12,
    port: 8080,
    previous: '4f9a1c2',
    minutesAgo: 120,
    revisions: [
      { sha: '7c3a2f1', ref: 'main', minutesAgo: 120 },
      { sha: '4f9a1c2', ref: 'main', minutesAgo: 26 * 60 },
      { sha: 'b81d3e0', ref: 'main', minutesAgo: 3 * 24 * 60 },
    ],
  },
  {
    id: 'home',
    nameKey: 'app.home',
    host: 'home.ele-a.be',
    url: 'https://home.ele-a.be',
    health: 'healthy',
    status: 'running',
    revision: '41b8e02',
    ref: 'main',
    previewCount: 1,
    revisionCount: 7,
    port: 8081,
    previous: '9d2e6b0',
    minutesAgo: 26 * 60,
    revisions: [
      { sha: '41b8e02', ref: 'main', minutesAgo: 26 * 60 },
      { sha: '9d2e6b0', ref: 'main', minutesAgo: 5 * 24 * 60 },
    ],
  },
  {
    id: 'notes',
    nameKey: 'app.notes',
    host: 'notes.ele-a.be',
    url: 'https://notes.ele-a.be',
    health: 'healthy',
    status: 'running',
    revision: '0a6c9d4',
    ref: 'main',
    previewCount: 0,
    revisionCount: 4,
    port: 8082,
    minutesAgo: 3 * 24 * 60,
    revisions: [
      { sha: '0a6c9d4', ref: 'main', minutesAgo: 3 * 24 * 60 },
      { sha: 'f5ab219', ref: 'main', minutesAgo: 12 * 24 * 60 },
    ],
  },
];

export type MockPreviewDeployment = {
  id: string;
  repo: string;
  host: string;
  status: 'running' | 'healthy' | 'failed';
  health: 'healthy' | 'unhealthy';
  expiresDays: number;
  minutesAgo: number;
};

export const previewDeployments: MockPreviewDeployment[] = [
  {
    id: 'recipes-7c3a2f1',
    repo: 'recipes',
    host: 'recipes-7c3a2f1.preview.ele-a.be',
    status: 'healthy',
    health: 'healthy',
    expiresDays: 3,
    minutesAgo: 45,
  },
  {
    id: 'notes-0a6c9d4',
    repo: 'notes',
    host: 'notes-0a6c9d4.preview.ele-a.be',
    status: 'running',
    health: 'healthy',
    expiresDays: 5,
    minutesAgo: 15,
  },
];

export type MockSystemDeployment = {
  id: string;
  repo: string;
  target: string;
  sha: string;
  status: 'running' | 'healthy';
  phase?: string;
  rollbackTarget?: string;
  minutesAgo: number;
};

export const systemDeployments: MockSystemDeployment[] = [
  {
    id: 'gaming-9f2c1ab',
    repo: 'gaming',
    target: 'r4tchet',
    sha: '9f2c1ab',
    status: 'running',
    phase: 'benchmark-gate',
    rollbackTarget: '8b1d0e4',
    minutesAgo: 12,
  },
  {
    id: 'hub-fd8d214',
    repo: 'hub',
    target: 'vps1',
    sha: 'fd8d214',
    status: 'healthy',
    rollbackTarget: 'f2aced1',
    minutesAgo: 10 * 60,
  },
  {
    id: 'towerd-3c7d901',
    repo: 'towerd',
    target: 'cl4nk',
    sha: '3c7d901',
    status: 'healthy',
    minutesAgo: 26 * 60,
  },
];

export const githubEvents: {
  id: string;
  text: string;
  detail: string;
  minutesAgo: number;
  tone: Tone;
}[] = [
  { id: 'evt_push', text: 'push · main · ele-a-be/hub', detail: 'fd8d214', minutesAgo: 4, tone: 'ok' },
  {
    id: 'evt_pr',
    text: 'pull_request · closed · ele-a-be/app-template',
    detail: '#42 merged',
    minutesAgo: 50,
    tone: 'ok',
  },
  {
    id: 'evt_workflow',
    text: 'workflow_run · failure · ele-a-be/gaming',
    detail: 'benchmark gate',
    minutesAgo: 180,
    tone: 'danger',
  },
];

export type MockGamingJob = {
  id: string;
  labelKey: TranslationKey;
  metaKey: TranslationKey;
  statusKey: TranslationKey;
  tone: Tone;
  minutesAgo: number;
  output: string;
};

export const gamingJobs: MockGamingJob[] = [
  {
    id: 'job_9f2c',
    labelKey: 'gaming.job.stream',
    metaKey: 'gaming.job.streamMeta',
    statusKey: 'status.ok',
    tone: 'ok',
    minutesAgo: 35,
    output: 'vibepollo × moonlight r1 · 1280×800 · 60 fps · H.264',
  },
  {
    id: 'job_8b1d',
    labelKey: 'gaming.job.matrix',
    metaKey: 'gaming.job.matrixMeta',
    statusKey: 'status.running',
    tone: 'info',
    minutesAgo: 12,
    output: 'host 1/2 · cell 2/6 · vibepollo × artemis r1',
  },
  {
    id: 'job_7a0c',
    labelKey: 'gaming.job.backup',
    metaKey: 'gaming.job.backupMeta',
    statusKey: 'status.ok',
    tone: 'ok',
    minutesAgo: 26 * 60,
    output: 'r4tchet · C:\\lab\\backups\\pre-patch.zip',
  },
];

export const gamingHosts = ['vibepollo', 'rubylight'];
export const gamingClients = ['moonlight', 'artemis', 'nightjar'];

export const lintIssues: { severity: 'warn'; fileKey: string; issueKey: TranslationKey }[] = [
  { severity: 'warn', fileKey: 'projects/infra/workers.md', issueKey: 'kb.lintIssue' },
];

export const hostStats = {
  hostname: 'vps1',
  uptime: '12d 04h',
  load: '0.42',
  cpu: '2 vCPU',
  memoryPercent: 71,
  memUsed: '1.48',
  memTotal: '2.08',
};
