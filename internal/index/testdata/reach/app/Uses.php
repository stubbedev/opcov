<?php

namespace App;

use Acme\Used;

final class Uses
{
    /**
     * @return \Acme\Documented
     */
    public function run(Used $used): object
    {
        return $used->make();
    }
}
