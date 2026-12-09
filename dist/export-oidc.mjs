import {run} from './bootstrap.mjs';

run('export-oidc').catch((err) => {
  console.error(`error: ${err.message}`);
  process.exit(1);
});
