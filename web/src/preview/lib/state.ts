import type { TaskFilter, MockConceptType } from './mock';
import type { PrimaryView } from './nav';

export type AppsMode = 'apps' | 'deployments' | 'github' | 'gaming';

export type PreviewUiState = {
  view: PrimaryView;
  appsMode: AppsMode;
  selectedTaskId: string;
  taskFilter: TaskFilter;
  taskMobileCockpit: boolean;
  selectedAppId: string;
  selectedConceptId: string;
  knowledgeQuery: string;
  knowledgeType: '' | MockConceptType;
  showLint: boolean;
};
