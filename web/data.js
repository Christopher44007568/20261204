// 浏览器内样例数据：数据集、已发布历史包、引用记录。
// 与 Go 数据模拟器（cmd/simulator）中的种子数据保持一致。

export const SAMPLE_DATASETS = [
  {
    id: "ds-001",
    name: "全国气象观测数据集",
    status: "published",
    draft: {
      source: "国家气象观测站",
      license: "CC-BY-4.0",
      sensitivity: "internal",
      version: 3,
      citations: ["doi:10.1000/meteo-2020", "doi:10.1000/meteo-2021"],
    },
    history: [
      { version: 1, packageUri: "pkg://ds-001/v1", publishedAt: "2025-01-15T08:00:00Z" },
      { version: 2, packageUri: "pkg://ds-001/v2", publishedAt: "2025-06-01T08:00:00Z" },
    ],
    citationRecords: [
      { doi: "doi:10.1000/meteo-2020", title: "2020 全国气象年报" },
      { doi: "doi:10.1000/meteo-2021", title: "2021 全国气象年报" },
    ],
  },
  {
    id: "ds-002",
    name: "城市交通卡口流量数据集",
    status: "published",
    draft: {
      source: "城市交通卡口",
      license: "ODbL-1.0",
      sensitivity: "restricted",
      version: 2,
      citations: ["doi:10.2000/traffic-1"],
    },
    history: [
      { version: 1, packageUri: "pkg://ds-002/v1", publishedAt: "2025-03-10T08:00:00Z" },
    ],
    citationRecords: [
      { doi: "doi:10.2000/traffic-1", title: "城市交通流量研究（一）" },
    ],
  },
];

export function maxPublishedVersion(dataset) {
  return dataset.history.reduce((m, h) => Math.max(m, h.version), 0);
}
