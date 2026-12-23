<?php

namespace App\Logging;

final class AuditLogger
{
    public function __invoke(array $config): object
    {
        return (object) $config;
    }
}
