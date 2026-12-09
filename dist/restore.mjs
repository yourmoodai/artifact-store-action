import {run} from './bootstrap.mjs';

run('restore').catch((err) => {
  console.error(`error: ${err.message}`);
  process.exit(1);
});
