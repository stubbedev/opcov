<?php

namespace Acme\Kit;

function retry(callable $operation): mixed
{
    return $operation();
}
