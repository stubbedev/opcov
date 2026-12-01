<?php

use App\Mcp\Servers\WeatherServer;
use Laravel\Mcp\Facades\Mcp;

Mcp::web('/mcp/weather', WeatherServer::class);

Mcp::local('weather', WeatherServer::class);

Mcp::local('dynamic', \App\Mcp\Servers\DynamicServer::class);
