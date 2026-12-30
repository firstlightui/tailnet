<?php

namespace FirstlightUI\Tailnet;

class Tailnet
{
    /**
     * Resume the saved identity or enrol with a key or interactive sign-in.
     *
     * @return array<string, mixed>
     */
    public function start(?string $authKey = null, string $hostName = 'nativephp-app'): array
    {
        return $this->call('Tailnet.Start', ['authKey' => $authKey, 'hostName' => $hostName]);
    }

    /** Rebuild the active node with its saved identity, without replaying an enrolment key. */
    public function restart(): array
    {
        return $this->call('Tailnet.Restart');
    }

    /**
     * Only needs_login carries authUrl. During needs_machine_auth wait for
     * approval. Only running carries addresses and proxy credentials.
     *
     * @return array<string, mixed>
     */
    public function status(): array
    {
        return $this->call('Tailnet.Status');
    }

    /** Request the system browser for the current login, without using the proxy. */
    public function openLogin(): bool
    {
        return ($this->call('Tailnet.OpenLogin')['opened'] ?? false) === true;
    }

    public function signOut(): void
    {
        $this->call('Tailnet.SignOut');
    }

    /**
     * Only send a request when this returns a URL. Passing null to the
     * HTTP client can send it directly instead of through the node.
     */
    public function proxyUrl(): ?string
    {
        $status = $this->status();

        $port = $status['proxyPort'] ?? null;
        $credential = $status['proxyCredential'] ?? null;
        $host = $status['proxyHost'] ?? null;

        if (($status['state'] ?? null) !== 'running'
            || ! is_int($port) || $port < 1 || $port > 65535
            || ! is_string($credential) || $credential === ''
            || ! in_array($host, ['127.0.0.1', '::1'], true)) {
            return null;
        }

        return sprintf(
            'socks5h://tsnet:%s@%s:%d',
            rawurlencode($credential),
            $host === '::1' ? '[::1]' : $host,
            $port,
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

        $result = nativephp_call($method, json_encode($params, JSON_FORCE_OBJECT | JSON_THROW_ON_ERROR));
        $response = is_string($result) ? json_decode($result, true) : null;

        return is_array($response) ? $response : [];
    }
}
