(function () {
  "use strict";

  var params = new URLSearchParams(location.hash.slice(1));
  var api = params.get("api") || location.origin;
  var token = params.get("t") || "";
  var pluginId = params.get("pid") || "com.example.template";
  var base = api + "/api/plugins/" + encodeURIComponent(pluginId) + "/proxy";

  var button = document.getElementById("hello");
  var output = document.getElementById("output");

  function setOutput(text) {
    output.textContent = text;
  }

  button.addEventListener("click", function () {
    setOutput("加载中...");
    fetch(base + "/hello", {
      method: "GET",
      headers: {
        "Accept": "application/json",
        "Authorization": "Bearer " + token
      }
    })
      .then(function (res) {
        return res.text().then(function (body) {
          if (!res.ok) {
            throw new Error("HTTP " + res.status + ": " + body);
          }
          return body;
        });
      })
      .then(function (body) {
        setOutput(body);
        window.parent.postMessage({ type: "leting:applied", pluginId: pluginId }, "*");
      })
      .catch(function (err) {
        setOutput(String(err));
      });
  });
})();
