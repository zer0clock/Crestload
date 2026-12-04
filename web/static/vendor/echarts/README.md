# ECharts vendor

- Package: Apache ECharts
- Version: 6.1.0
- Source: https://cdn.jsdelivr.net/npm/echarts@6.1.0/dist/echarts.min.js
- License: Apache-2.0 (see LICENSE)
- Notice: see NOTICE

This file is vendored so the crestload single binary stays offline and needs no
Node build step. Loaded with:

  <script src="/vendor/echarts/echarts.min.js"></script>

Upgrade procedure: replace echarts.min.js, LICENSE and NOTICE with the same
version from the official npm package, then run the UI browser smoke test.
