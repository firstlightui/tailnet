<?php

namespace FirstlightUI\Tailnet;

class Tailnet
{
    /**
     * Start the node. The auth key is only needed the first time; the node
     * keeps its identity in app storage after that.
     *
     * @return array<string, mixed>
     */
    public function start(?string $authKey = null, string $hostName = 'nativephp-app'): array
    {
        return $this->call('Tailnet.Start', ['authKey' => $authKey, 'hostName' => $hostName]);
    }

    /**
     * state is one of stopped, starting, running or error. When running it
     * also has ip4, ip6, proxyHost, proxyPort and proxyCredential.
     *
     * @return array<string, mixed>
     */
    public function status(): array
    {
        return $this->call('Tailnet.Status');
    }

    public function signOut(): void
    {
        $this->call('Tailnet.SignOut');
    }

    /**
     * A proxy URL for Laravel's HTTP client, such as
     * Http::withOptions(['proxy' => Tailnet::proxyUrl()]). socks5h makes the
     * node resolve host names, so MagicDNS names work.
     */
    public function proxyUrl(): ?string
    {
        $status = $this->status();

        if (($status['state'] ?? null) !== 'running' || empty($status['proxyPort'])) {
            return null;
        }

        return sprintf(
            'socks5h://tsnet:%s@%s:%d',
            rawurlencode((string) $status['proxyCredential']),
            $status['proxyHost'],
            $status['proxyPort'],
        );
    }

    /**
     * @param  array<string, mixed>  $params
     * @return array<string, mixed>
     */
    private function call(string $method, array $params = []): array
    {
        if (! function_exists('nativephp_call')) {
            return ['state' => 'unavailable'];
        }

        $result = nativephp_call($method, json_encode($params, JSON_FORCE_OBJECT));

        return is_string($result) ? (json_decode($result, true) ?: []) : [];
    }
}
