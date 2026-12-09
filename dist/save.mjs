import {run} from './bootstrap.mjs';

run('save').catch((err) => {
  console.error(`error: ${err.message}`);
  process.exit(1);
});
