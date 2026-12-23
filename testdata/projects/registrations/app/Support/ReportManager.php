<?php

namespace App\Support;

use Illuminate\Support\Manager;

class ReportManager extends Manager
{
    public function getDefaultDriver()
    {
        return $this->config->get('reports.driver');
    }
}
