// Sends www.tokevo.dev to tokevo.dev, keeping the path and query.
export default {
  fetch(request) {
    const url = new URL(request.url);
    url.hostname = "tokevo.dev";
    return Response.redirect(url, 301);
  },
};
