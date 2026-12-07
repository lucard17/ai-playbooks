// Web half of the ai-playbooks plugin. Plain JavaScript, no bundler: Mattermost exposes React on window.
// Stage 1 skeleton: a placeholder channel-header button that opens a placeholder right-hand panel.
(function () {
    const React = window.React;
    const h = React.createElement;
    const ID = "ai-playbooks";

    function Panel() {
        return h("div", {style: {padding: 16, color: "var(--center-channel-color)", background: "var(--center-channel-bg)", height: "100%"}},
            h("h3", {}, "Playbooks"),
            h("p", {}, "The plan will be readable here."));
    }

    function Icon() {
        return h("i", {className: "icon icon-clipboard-text-outline"});
    }

    class PluginClass {
        initialize(registry, store) {
            const rhs = registry.registerRightHandSidebarComponent({component: Panel, title: "Playbooks"});
            registry.registerChannelHeaderButtonAction(h(Icon), () => store.dispatch(rhs.toggleRHSPlugin), "Playbooks", "Playbooks");
        }
    }
    window.registerPlugin(ID, new PluginClass());
})();
