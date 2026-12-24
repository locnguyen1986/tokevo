export default {
  fetch(request) {
    const url = new URL(request.url);
    url.hostname = "tokevo.dev";
    return Response.redirect(url, 301);
  },
};
