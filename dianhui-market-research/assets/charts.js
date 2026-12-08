// 点汇文档市场调研 - 图表逻辑
(function () {
  var style = getComputedStyle(document.documentElement);
  var accent = style.getPropertyValue('--accent').trim();
  var accent2 = style.getPropertyValue('--accent2').trim();
  var ink = style.getPropertyValue('--ink').trim();
  var muted = style.getPropertyValue('--muted').trim();
  var rule = style.getPropertyValue('--rule').trim();

  // ---------- Chart 1: 市场规模趋势 ----------
  var el1 = document.getElementById('chart-market');
  if (el1) {
    var c1 = echarts.init(el1, null, { renderer: 'svg' });
    c1.setOption({
      animation: false,
      tooltip: { trigger: 'axis', appendToBody: true },
      legend: { data: ['协同办公市场(宽口径)', '协作创作工具', '协同办公平台(窄口径)'], textStyle: { color: muted }, top: 0 },
      grid: { left: 55, right: 20, top: 55, bottom: 40 },
      xAxis: { type: 'category', data: ['2023', '2024', '2025', '2026'], axisLine: { lineStyle: { color: rule } }, axisLabel: { color: muted } },
      yAxis: { type: 'value', name: '亿元', nameTextStyle: { color: muted }, axisLabel: { color: muted }, splitLine: { lineStyle: { color: rule } } },
      series: [
        { name: '协同办公市场(宽口径)', type: 'line', smooth: true, data: [330, null, 414.8, null], lineStyle: { color: accent, width: 3 }, itemStyle: { color: accent }, connectNulls: false, symbol: 'circle', symbolSize: 8 },
        { name: '协作创作工具', type: 'line', smooth: true, data: [null, 103.5, 128.6, null], lineStyle: { color: accent2, width: 3 }, itemStyle: { color: accent2 }, connectNulls: false, symbol: 'circle', symbolSize: 8 },
        { name: '协同办公平台(窄口径)', type: 'line', smooth: true, data: [null, null, 139, 163], lineStyle: { color: muted, width: 2, type: 'dashed' }, itemStyle: { color: muted }, connectNulls: false, symbol: 'circle', symbolSize: 7 }
      ]
    });
    window.addEventListener('resize', function () { c1.resize(); });
  }

  // ---------- Chart 2: 竞品个人版年费 ----------
  var el2 = document.getElementById('chart-pricing');
  if (el2) {
    var c2 = echarts.init(el2, null, { renderer: 'svg' });
    var products = ['看云专业版', '语雀专业版', '腾讯文档超级会员', '石墨超级会员', '语雀企业版(人均)', '有道云专业版', 'Notion Plus(折合)', '印象笔记专业版', '飞书商业标准(人均)'];
    var prices = [108, 99, 158, 250, 200, 348, 396, 398, 600];
    c2.setOption({
      animation: false,
      tooltip: { trigger: 'axis', appendToBody: true, formatter: '{b}: ¥{c}/年' },
      grid: { left: 160, right: 60, top: 20, bottom: 30 },
      xAxis: { type: 'value', name: '元/年', nameTextStyle: { color: muted }, axisLabel: { color: muted }, splitLine: { lineStyle: { color: rule } } },
      yAxis: { type: 'category', data: products, axisLine: { lineStyle: { color: rule } }, axisLabel: { color: ink } },
      series: [{
        type: 'bar', data: prices,
        itemStyle: { color: accent2, borderRadius: [0, 4, 4, 0] },
        label: { show: true, position: 'right', color: ink, formatter: '¥{c}' }
      }]
    });
    window.addEventListener('resize', function () { c2.resize(); });
  }

  // ---------- Chart 3: 竞品定位散点图 ----------
  var el3 = document.getElementById('chart-positioning');
  if (el3) {
    var c3 = echarts.init(el3, null, { renderer: 'svg' });
    // [x: 内容创作→开发者基础设施, y: 封闭锁定→开放可迁移, name]
    var data = [
      { value: [2, 1], name: '腾讯文档', itemStyle: { color: accent2 }, symbolSize: 13 },
      { value: [2, 2], name: '石墨文档', itemStyle: { color: accent2 }, symbolSize: 13 },
      { value: [4, 3], name: '语雀', itemStyle: { color: accent2 }, symbolSize: 13 },
      { value: [3, 2], name: '飞书文档', itemStyle: { color: accent2 }, symbolSize: 13 },
      { value: [5, 5], name: '看云', itemStyle: { color: accent2 }, symbolSize: 13 },
      { value: [5, 4], name: 'Notion', itemStyle: { color: muted }, symbolSize: 13 },
      { value: [6, 7], name: 'Halo', itemStyle: { color: accent2 }, symbolSize: 13 },
      { value: [7, 8], name: 'GitBook', itemStyle: { color: muted }, symbolSize: 13 },
      { value: [8, 8], name: 'Vercel', itemStyle: { color: muted }, symbolSize: 13 },
      { value: [8, 9], name: 'Cloudflare Pages', itemStyle: { color: muted }, symbolSize: 13 },
      { value: [7, 9], name: '点汇文档', itemStyle: { color: accent, borderColor: ink, borderWidth: 2 }, symbolSize: 22 }
    ];
    c3.setOption({
      animation: false,
      tooltip: { appendToBody: true, formatter: function (p) { return p.data.name + '<br/>定位：' + (p.value[0] < 5 ? '内容创作' : '开发者基础设施') + ' / ' + (p.value[1] < 5 ? '封闭' : '开放'); } },
      grid: { left: 60, right: 30, top: 30, bottom: 70 },
      xAxis: { type: 'value', min: 0, max: 10, name: '内容创作  ←──────────────→  开发者基础设施', nameLocation: 'middle', nameGap: 32, nameTextStyle: { color: muted }, axisLabel: { color: muted }, splitLine: { lineStyle: { color: rule } } },
      yAxis: { type: 'value', min: 0, max: 10, name: '开放可迁移\n↑\n|\n封闭锁定', nameLocation: 'middle', nameGap: 50, nameTextStyle: { color: muted }, axisLabel: { color: muted }, splitLine: { lineStyle: { color: rule } } },
      series: [{
        type: 'scatter', data: data,
        label: { show: true, formatter: function (p) { return p.data.name; }, position: 'top', color: ink, fontSize: 11, fontWeight: 600 }
      }]
    });
    window.addEventListener('resize', function () { c3.resize(); });
  }
})();
