<?php

namespace App\Service;

class Mailer
{
    public function send(string $to): bool
    {
        $ok = $to !== '';
        // @codeCoverageIgnoreStart
        if (!$ok) {
            error_log('empty recipient');
        }
        // @codeCoverageIgnoreEnd
        return $ok;
    }

    /**
     * @codeCoverageIgnore
     */
    public function debug(): void
    {
        var_dump($this);
    }

    /**
     * @deprecated use send()
     */
    public function sendLegacy(string $to): bool
    {
        return $this->send($to);
    }
}

function format_address(string $name, string $mail): string
{
    return sprintf('%s <%s>', $name, $mail);
}
