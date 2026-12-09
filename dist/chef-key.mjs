import {run} from './bootstrap.mjs';

run('chef-key').catch((err) => {
  console.error(`error: ${err.message}`);
  process.exit(1);
});
