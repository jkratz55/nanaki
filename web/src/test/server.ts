import { setupServer } from 'msw/node';
import { catalogHandlers } from './handlers/catalog';
import { changeHandlers } from './handlers/changes';
import { instanceHandlers } from './handlers/instances';
import { operationHandlers } from './handlers/operations';
import { sessionHandlers } from './handlers/session';

/** Answers the requests of tests. A test replaces answers with `server.use(...)`. */
export const server = setupServer(
  ...sessionHandlers,
  ...changeHandlers,
  ...catalogHandlers,
  ...instanceHandlers,
  ...operationHandlers,
);
