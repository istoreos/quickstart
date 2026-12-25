// Compatibility entry for the deployed storage UX gate. No fixture responses.
for(const name of ['STORAGE_SMOKE_BASE','STORAGE_SMOKE_SESSION','STORAGE_SMOKE_OUTPUT'])if(!process.env[name])throw Error('Explicit target, private session and evidence output required');
process.env.STORAGE_UX_LIVE='1';
process.env.STORAGE_PRODUCTION_URL=process.env.STORAGE_SMOKE_BASE;
process.env.STORAGE_UX_SESSION=process.env.STORAGE_SMOKE_SESSION;
process.env.STORAGE_REVIEW_OUTPUT=process.env.STORAGE_SMOKE_OUTPUT;
require('../review-storage-ux.cjs');
