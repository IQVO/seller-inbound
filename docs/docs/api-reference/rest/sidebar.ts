import type { SidebarsConfig } from "@docusaurus/plugin-content-docs";

const sidebar: SidebarsConfig = {
  apisidebar: [
    {
      type: "doc",
      id: "api-reference/rest/seller-inbound-api",
    },
    {
      type: "category",
      label: "Sellers",
      link: {
        type: "doc",
        id: "api-reference/rest/sellers",
      },
      items: [
        {
          type: "doc",
          id: "api-reference/rest/onboard-seller",
          label: "Onboard a seller (OnboardSeller)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/suspend-seller",
          label: "Suspend a seller (SuspendSeller)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/reinstate-seller",
          label: "Reinstate a seller (ReinstateSeller)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/get-seller-scorecard",
          label: "Get a seller's compliance scorecard (GetSellerScorecard)",
          className: "api-method get",
        },
        {
          type: "doc",
          id: "api-reference/rest/get-seller-capacity-allocations",
          label: "Get a seller's inbound capacity reservations (GetSellerCapacityAllocations)",
          className: "api-method get",
        },
      ],
    },
    {
      type: "category",
      label: "Inbound Plans",
      link: {
        type: "doc",
        id: "api-reference/rest/inbound-plans",
      },
      items: [
        {
          type: "doc",
          id: "api-reference/rest/create-inbound-plan",
          label: "Create an inbound plan (CreateInboundPlan)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/get-inbound-plan",
          label: "Get an inbound plan (GetInboundPlan)",
          className: "api-method get",
        },
        {
          type: "doc",
          id: "api-reference/rest/confirm-inbound-plan",
          label: "Confirm an inbound plan (ConfirmInboundPlan)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/get-inbound-plan-placement-options",
          label: "Read the placement options of a DRAFT inbound plan (GetInboundPlanPlacementOptions)",
          className: "api-method get",
        },
        {
          type: "doc",
          id: "api-reference/rest/confirm-inbound-plan-placement",
          label: "Confirm a placement option of a DRAFT inbound plan (ConfirmInboundPlanPlacement)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/cancel-inbound-plan",
          label: "Cancel an inbound plan (CancelInboundPlan)",
          className: "api-method post",
        },
      ],
    },
    {
      type: "category",
      label: "Inbound Shipments",
      link: {
        type: "doc",
        id: "api-reference/rest/inbound-shipments",
      },
      items: [
        {
          type: "doc",
          id: "api-reference/rest/create-inbound-shipment",
          label: "Open an inbound shipment (CreateInboundShipment)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/add-carton",
          label: "Add a carton (AddCarton)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/label-inbound-shipment",
          label: "Label an inbound shipment (LabelShipment)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/get-shipment-labels",
          label: "Get the label data (GetLabels)",
          className: "api-method get",
        },
        {
          type: "doc",
          id: "api-reference/rest/ship-inbound-shipment",
          label: "Ship an inbound shipment (ShipInboundShipment)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/get-inbound-shipment",
          label: "Get an inbound shipment (GetInboundShipment)",
          className: "api-method get",
        },
      ],
    },
    {
      type: "category",
      label: "Placement",
      link: {
        type: "doc",
        id: "api-reference/rest/placement",
      },
      items: [
        {
          type: "doc",
          id: "api-reference/rest/compute-placement-plan",
          label: "Compute a placement plan for one seller item (ComputePlacementPlan)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/list-placement-plans",
          label: "Page the placement plans of one seller item, newest first",
          className: "api-method get",
        },
        {
          type: "doc",
          id: "api-reference/rest/get-placement-plan",
          label: "Read one placement plan in any state",
          className: "api-method get",
        },
        {
          type: "doc",
          id: "api-reference/rest/accept-placement-plan",
          label: "Accept a SUGGESTED plan (AcceptPlacementPlan)",
          className: "api-method post",
        },
      ],
    },
    {
      type: "category",
      label: "Demand Forecast",
      link: {
        type: "doc",
        id: "api-reference/rest/demand-forecast",
      },
      items: [
        {
          type: "doc",
          id: "api-reference/rest/create-demand-calendar-entry",
          label: "Declare a demand calendar entry (CreateDemandCalendarEntry)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/list-demand-calendar-entries",
          label: "List the demand calendar entries",
          className: "api-method get",
        },
        {
          type: "doc",
          id: "api-reference/rest/retire-demand-calendar-entry",
          label: "Retire a demand calendar entry (RetireDemandCalendarEntry)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/list-demand-forecasts",
          label: "Read the forward demand forecast of one item",
          className: "api-method get",
        },
      ],
    },
    {
      type: "category",
      label: "Fast Assortment",
      link: {
        type: "doc",
        id: "api-reference/rest/fast-assortment",
      },
      items: [
        {
          type: "doc",
          id: "api-reference/rest/compute-fast-assortment-plan",
          label: "Compute the fast assortment advisory of one node (ComputeFastAssortmentPlan)",
          className: "api-method post",
        },
        {
          type: "doc",
          id: "api-reference/rest/list-fast-assortment-plans",
          label: "Page the fast assortment plans, newest first",
          className: "api-method get",
        },
        {
          type: "doc",
          id: "api-reference/rest/get-fast-assortment-plan",
          label: "Read one fast assortment plan in any state",
          className: "api-method get",
        },
        {
          type: "doc",
          id: "api-reference/rest/get-fast-assortment-coverage",
          label: "Measure a fast assortment plan against the released demand of its region",
          className: "api-method get",
        },
      ],
    },
    {
      type: "category",
      label: "Reports",
      link: {
        type: "doc",
        id: "api-reference/rest/reports",
      },
      items: [
        {
          type: "doc",
          id: "api-reference/rest/get-seller-inbound-performance-report",
          label: "Seller-inbound performance, per UTC day (GetSellerInboundPerformanceReport)",
          className: "api-method get",
        },
        {
          type: "doc",
          id: "api-reference/rest/get-forecast-accuracy-report",
          label: "Forecast error and placement hit rate, per UTC week (GetForecastAccuracyReport)",
          className: "api-method get",
        },
        {
          type: "doc",
          id: "api-reference/rest/get-report-freshness",
          label: "How far the analytics projection is behind (GetReportFreshness)",
          className: "api-method get",
        },
      ],
    },
  ],
};

export default sidebar.apisidebar;
