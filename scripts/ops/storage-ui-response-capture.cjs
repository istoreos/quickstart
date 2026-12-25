// Browser Response bodies belong to a document and may disappear on navigation.
// Copy the real JSON before delivering the unchanged response to that document.
async function captureReadJSON(route, received) {
 const response=await route.fetch();
 const captured={status:response.status(),body:await response.json()};
 received(captured);
 await route.fulfill({response});
}
module.exports={captureReadJSON};
